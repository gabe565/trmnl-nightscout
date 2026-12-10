package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

const (
	CredentialsFile = "nocturne.json"
	refreshBefore   = time.Minute
	retryDelay      = 30 * time.Second
)

var (
	ErrNotConnected = errors.New("not connected to Nocturne")
	ErrPending      = errors.New("waiting for Nocturne authorization")
	//nolint:staticcheck
	ErrExpired = errors.New("Nocturne connection expired or was revoked")
)

// Credentials are persisted to disk since the refresh token rotates on every refresh.
type Credentials struct {
	URL          string    `json:"url"`
	ClientID     string    `json:"client_id"`
	TokenURL     string    `json:"token_url"`
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	Expiry       time.Time `json:"expiry"`
}

func NewStore(client *http.Client, serverURL, path, version string) *Store {
	return &Store{
		client:    client,
		serverURL: normalizeURL(serverURL),
		path:      path,
		version:   version,
		wake:      make(chan struct{}, 1),
	}
}

// Store manages Nocturne credentials for a single server.
// When no valid credentials are available, [Store.Run] performs the device flow,
// logging the code that must be approved in Nocturne.
type Store struct {
	client    *http.Client
	serverURL string
	path      string
	version   string
	wake      chan struct{}

	mu      sync.Mutex
	creds   *Credentials
	pending *oauth2.DeviceAuthResponse
}

func normalizeURL(u string) string {
	return strings.TrimRight(u, "/")
}

func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	b, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.creds = nil
			return nil
		}
		return err
	}

	var creds Credentials
	if err := json.Unmarshal(b, &creds); err != nil {
		return fmt.Errorf("failed to parse Nocturne credentials: %w", err)
	}

	if normalizeURL(creds.URL) != s.serverURL {
		slog.Warn("Ignoring Nocturne credentials for a different server", "file", s.path, "url", creds.URL)
		s.creds = nil
		return nil
	}

	s.creds = &creds
	slog.Info("Loaded Nocturne credentials", "file", s.path)
	return nil
}

func (s *Store) saveLocked(creds *Credentials) error {
	//nolint:gosec // Written with 0600 permissions
	b, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomic(s.path, b); err != nil {
		return err
	}
	s.creds = creds
	return nil
}

func (s *Store) clearLocked() error {
	s.creds = nil
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func writeFileAtomic(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() {
		_ = os.Remove(tmp)
	}()

	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// requestAuthLocked wakes [Store.Run] to begin the device flow.
func (s *Store) requestAuthLocked() error {
	select {
	case s.wake <- struct{}{}:
	default:
	}
	if s.pending != nil {
		return fmt.Errorf("%w: visit %s and enter code %s", ErrPending, s.pending.VerificationURI, s.pending.UserCode)
	}
	return ErrPending
}

// Token returns a valid access token, refreshing it if necessary.
func (s *Store) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.creds == nil {
		return "", s.requestAuthLocked()
	}

	if s.creds.AccessToken != "" && time.Until(s.creds.Expiry) > refreshBefore {
		return s.creds.AccessToken, nil
	}

	slog.Debug("Refreshing Nocturne access token")
	conf := &oauth2.Config{
		ClientID: s.creds.ClientID,
		Endpoint: oauth2.Endpoint{
			TokenURL:  s.creds.TokenURL,
			AuthStyle: oauth2.AuthStyleInParams,
		},
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.client)
	tok, err := conf.TokenSource(ctx, &oauth2.Token{
		RefreshToken: s.creds.RefreshToken,
		Expiry:       time.Unix(1, 0),
	}).Token()
	if err != nil {
		if retrieveErr := (*oauth2.RetrieveError)(nil); errors.As(err, &retrieveErr) &&
			retrieveErr.ErrorCode == "invalid_grant" {
			slog.Warn("Nocturne refresh token was rejected; clearing credentials", "error", err)
			if err := s.clearLocked(); err != nil {
				slog.Error("Failed to remove Nocturne credentials", "error", err)
			}
			_ = s.requestAuthLocked()
			return "", ErrExpired
		}
		return "", err
	}

	creds := *s.creds
	creds.AccessToken = tok.AccessToken
	creds.Expiry = tok.Expiry
	if tok.RefreshToken != "" {
		creds.RefreshToken = tok.RefreshToken
	}
	if err := s.saveLocked(&creds); err != nil {
		// Keep the rotated token in memory even if it couldn't be persisted
		slog.Error("Failed to save Nocturne credentials", "error", err)
		s.creds = &creds
	}
	return creds.AccessToken, nil
}

// Invalidate forces the access token to be refreshed on the next call to [Store.Token].
func (s *Store) Invalidate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.creds != nil {
		s.creds.Expiry = time.Time{}
	}
}

// HasCredentials reports whether credentials are loaded.
func (s *Store) HasCredentials() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.creds != nil
}

// Run performs the device flow whenever [Store.Token] is called without valid credentials.
// It blocks until ctx is canceled.
func (s *Store) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		}

		s.mu.Lock()
		connected := s.creds != nil
		s.mu.Unlock()
		if !connected {
			s.authorize(ctx)
		}
	}
}

// authorize retries the device flow until it succeeds or ctx is canceled.
func (s *Store) authorize(ctx context.Context) {
	var (
		meta     *Metadata
		clientID string
	)
	for {
		err := func() error {
			var err error
			if meta == nil {
				if meta, err = Discover(ctx, s.client, s.serverURL); err != nil {
					return err
				}
			}
			if clientID == "" {
				// Reuse the client across attempts so an expired code doesn't register a new app
				if clientID, err = Register(ctx, s.client, meta.RegistrationEndpoint, s.version); err != nil {
					return err
				}
				slog.Debug("Registered Nocturne client", "client_id", clientID)
			}
			return s.connect(ctx, meta, clientID)
		}()
		if err == nil {
			return
		}

		s.mu.Lock()
		s.pending = nil
		s.mu.Unlock()
		if ctx.Err() != nil {
			return
		}

		slog.Error("Nocturne authorization failed; retrying", "error", err, "in", retryDelay)
		select {
		case <-ctx.Done():
			return
		case <-time.After(retryDelay):
		}
	}
}

func (s *Store) connect(ctx context.Context, meta *Metadata, clientID string) error {
	conf := oauthConfig(clientID, meta)
	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.client)
	auth, err := conf.DeviceAuth(ctx)
	if err != nil {
		return err
	}

	s.mu.Lock()
	s.pending = auth
	s.mu.Unlock()

	verifyURL := auth.VerificationURIComplete
	if verifyURL == "" {
		verifyURL = auth.VerificationURI
	}
	slog.Warn("Nocturne authorization required. Open the URL and approve the code to continue.",
		"url", verifyURL,
		"code", auth.UserCode,
		"expires", auth.Expiry.Format(time.RFC3339),
	)

	// Nocturne answers polls that arrive even slightly early with slow_down, which adds 5s
	// to the interval each time. Poll a second slower than asked to absorb network jitter.
	if auth.Interval == 0 {
		auth.Interval = 5
	}
	auth.Interval++

	tok, err := conf.DeviceAccessToken(ctx, auth)
	if err != nil {
		return err
	}

	creds := &Credentials{
		URL:          s.serverURL,
		ClientID:     clientID,
		TokenURL:     meta.TokenEndpoint,
		AccessToken:  tok.AccessToken,
		RefreshToken: tok.RefreshToken,
		Expiry:       tok.Expiry,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = nil
	if err := s.saveLocked(creds); err != nil {
		// Keep the token in memory so the app still works, but it won't survive a restart
		slog.Error("Failed to save Nocturne credentials", "error", err)
		s.creds = creds
	}
	slog.Info("Connected to Nocturne", "url", s.serverURL)
	return nil
}
