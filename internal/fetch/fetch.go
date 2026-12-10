package fetch

import (
	"context"
	"crypto/sha1" //nolint:gosec
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"time"

	"gabe565.com/trmnl-nightscout/internal/config"
	"gabe565.com/trmnl-nightscout/internal/nightscout"
	"gabe565.com/trmnl-nightscout/internal/oauth"
	"gabe565.com/trmnl-nightscout/internal/util"
	"gabe565.com/utils/httpx"
	"golang.org/x/sync/errgroup"
)

var (
	ErrHTTP        = errors.New("unexpected HTTP error")
	ErrNotModified = errors.New("not modified")
)

func New(conf *config.Config) (*Fetch, error) {
	var rootCAs *x509.CertPool
	if conf.NightscoutCACertPath != "" {
		rootCAs = x509.NewCertPool()

		pemCerts, err := os.ReadFile(conf.NightscoutCACertPath)
		if err != nil {
			return nil, err
		}

		for len(pemCerts) != 0 {
			var block *pem.Block
			if block, pemCerts = pem.Decode(pemCerts); block == nil {
				break
			}
			if block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
				continue
			}

			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return nil, err
			}

			rootCAs.AddCert(cert)
		}
	}

	transport := http.DefaultTransport.(*http.Transport).Clone() //nolint:errcheck
	transport.TLSClientConfig = &tls.Config{
		InsecureSkipVerify: conf.NightscoutInsecureSkipTLSVerify, //nolint:gosec
		RootCAs:            rootCAs,
	}

	ua := httpx.BuildUserAgent("trmnl-nightscout", util.Version.Version, util.Version.Commit.Short())

	f := &Fetch{
		config: conf,
		client: &http.Client{
			Transport: httpx.NewUserAgentTransport(transport, ua),
			Timeout:   time.Minute,
		},
	}

	switch {
	case conf.NightscoutToken != "":
		rawChecksum := sha1.Sum([]byte(conf.NightscoutToken)) //nolint:gosec
		f.tokenChecksum = hex.EncodeToString(rawChecksum[:])
		slog.Debug("Generated token checksum", "value", f.tokenChecksum)
		f.detected = true
	case conf.NocturneOAuth != nil && !*conf.NocturneOAuth:
		f.detected = true
	default:
		f.oauth = oauth.NewStore(
			f.client,
			conf.NightscoutURL,
			filepath.Join(conf.DataDir, oauth.CredentialsFile),
			util.Version.Version,
		)
		if err := f.oauth.Load(); err != nil {
			return nil, err
		}
		// Skip detection if forced or already connected, so a server outage at startup can't disable OAuth
		if (conf.NocturneOAuth != nil && *conf.NocturneOAuth) || f.oauth.HasCredentials() {
			f.useOAuth = true
			f.detected = true
		}
	}

	return f, nil
}

type Fetch struct {
	config         *config.Config
	client         *http.Client
	oauth          *oauth.Store
	detected       bool
	useOAuth       bool
	tokenChecksum  string
	propertiesEtag string
	entriesEtag    string
}

type Response struct {
	Properties nightscout.Properties
	Entries    []nightscout.SGVv1
}

// OAuth returns the Nocturne credential store, or nil if Nocturne OAuth is disabled.
func (f *Fetch) OAuth() *oauth.Store {
	return f.oauth
}

// detectOAuth checks whether the server supports Nocturne connected apps.
// Network errors are returned so detection is retried on the next fetch.
func (f *Fetch) detectOAuth(ctx context.Context) error {
	if f.detected {
		return nil
	}

	_, err := oauth.Discover(ctx, f.client, f.config.NightscoutURL)
	switch {
	case err == nil:
		slog.Info("Detected Nocturne server; using connected apps for authentication")
		f.useOAuth = true
	case errors.Is(err, oauth.ErrUnsupported):
		slog.Debug("Server does not support Nocturne connected apps", "error", err)
		f.useOAuth = false
	default:
		return fmt.Errorf("failed to detect server type: %w", err)
	}
	f.detected = true
	return nil
}

func (f *Fetch) Do(ctx context.Context) (*Response, error) {
	if err := f.detectOAuth(ctx); err != nil {
		return nil, err
	}

	response := &Response{}

	group, ctx := errgroup.WithContext(ctx)

	group.Go(func() error {
		properties, err := f.fetchProperties(ctx)
		if err != nil {
			return err
		}
		response.Properties = *properties
		return nil
	})

	group.Go(func() error {
		entries, err := f.fetchEntries(ctx)
		if err != nil {
			return err
		}
		response.Entries = entries
		return err
	})

	err := group.Wait()
	if err != nil {
		return nil, err
	}
	return response, err
}

func (f *Fetch) request(ctx context.Context, url, etag string, target any) (*http.Response, error) {
	start := time.Now()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}

	if f.useOAuth {
		token, err := f.oauth.Token(ctx)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
	} else if f.tokenChecksum != "" {
		req.Header.Set("Api-Secret", f.tokenChecksum)
	}

	slog.Debug("Fetching data",
		"etag", etag != "",
		"secret", f.tokenChecksum != "",
		"oauth", f.useOAuth,
	)

	res, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
	}()

	switch res.StatusCode {
	case http.StatusNotModified:
		slog.Debug("Data was not modified", "took", time.Since(start))
		return res, ErrNotModified
	case http.StatusOK:
		// Decode JSON
		if err := json.NewDecoder(res.Body).Decode(target); err != nil {
			return nil, err
		}

		slog.Debug("Parsed response", "took", time.Since(start), "data", target)
		return res, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		if f.useOAuth {
			// The access token may have been revoked before it expired
			f.oauth.Invalidate()
		}
		return res, fmt.Errorf("%w: %d", ErrHTTP, res.StatusCode)
	default:
		return res, fmt.Errorf("%w: %d", ErrHTTP, res.StatusCode)
	}
}

func (f *Fetch) fetchProperties(ctx context.Context) (*nightscout.Properties, error) {
	u, err := url.Parse(f.config.NightscoutURL)
	if err != nil {
		return nil, err
	}

	u.Path = path.Join(u.Path, "/api/v2/properties/bgnow,delta,direction")

	var properties *nightscout.Properties
	res, err := f.request(ctx, u.String(), f.propertiesEtag, &properties)
	if err != nil {
		if !errors.Is(err, ErrNotModified) {
			f.propertiesEtag = ""
		}
		return nil, err
	}
	_ = res.Body.Close()

	f.propertiesEtag = res.Header.Get("ETag")
	return properties, nil
}

func (f *Fetch) fetchEntries(ctx context.Context) ([]nightscout.SGVv1, error) {
	u, err := url.Parse(f.config.NightscoutURL)
	if err != nil {
		return nil, err
	}

	u.Path = path.Join(u.Path, "/api/v1/entries.json")

	q := u.Query()
	count := strconv.FormatInt(int64(f.config.Render.GraphDuration/f.config.UpdateInterval), 10)
	q.Set("count", count)
	u.RawQuery = q.Encode()
	find := strconv.FormatInt(time.Now().Add(-f.config.Render.GraphDuration).Unix(), 10)
	u.RawQuery += "&find[date][$gte]=" + find

	var entries []nightscout.SGVv1
	res, err := f.request(ctx, u.String(), f.entriesEtag, &entries)
	if err != nil {
		if !errors.Is(err, ErrNotModified) {
			f.entriesEtag = ""
		}
		return nil, err
	}
	_ = res.Body.Close()

	f.entriesEtag = res.Header.Get("ETag")
	return entries, nil
}
