package oauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

type fakeServer struct {
	*httptest.Server
	registrations atomic.Int32
	polls         atomic.Int32
	refreshToken  atomic.Value
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	f := &fakeServer{}
	f.refreshToken.Store("refresh-1")

	writeJSON := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"token_endpoint":                f.URL + "/api/oauth/token",
			"device_authorization_endpoint": "/api/oauth/device",
			"registration_endpoint":         "/api/oauth/register",
			"revocation_endpoint":           "/api/oauth/revoke",
		})
	})
	mux.HandleFunc("POST /api/oauth/register", func(w http.ResponseWriter, r *http.Request) {
		var req registrationRequest
		if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&req)) {
			return
		}
		assert.Equal(t, SoftwareID, req.SoftwareID)
		assert.Equal(t, Scope, req.Scope)
		assert.NotNil(t, req.RedirectURIs)
		f.registrations.Add(1)
		writeJSON(w, http.StatusCreated, map[string]string{"client_id": "client-1"})
	})
	mux.HandleFunc("POST /api/oauth/device", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "client-1", r.FormValue("client_id"))
		assert.Equal(t, Scope, r.FormValue("scope"))
		writeJSON(w, http.StatusOK, map[string]any{
			"device_code":               "device-1",
			"user_code":                 "BCTV-3KMN",
			"verification_uri":          f.URL + "/oauth/device",
			"verification_uri_complete": f.URL + "/oauth/device?user_code=BCTV-3KMN",
			"expires_in":                1800,
			"interval":                  1,
		})
	})
	mux.HandleFunc("POST /api/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		switch r.FormValue("grant_type") {
		case "urn:ietf:params:oauth:grant-type:device_code":
			assert.Equal(t, "device-1", r.FormValue("device_code"))
			if f.polls.Add(1) == 1 {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "authorization_pending"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"access_token":  "access-1",
				"token_type":    "Bearer",
				"expires_in":    900,
				"refresh_token": "refresh-1",
				"scope":         Scope,
			})
		case "refresh_token":
			if r.FormValue("refresh_token") != f.refreshToken.Load() {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
				return
			}
			f.refreshToken.Store("refresh-2")
			writeJSON(w, http.StatusOK, map[string]any{
				"access_token":  "access-2",
				"token_type":    "Bearer",
				"expires_in":    900,
				"refresh_token": "refresh-2",
			})
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		}
	})

	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func newTestStore(t *testing.T, serverURL string) *Store {
	t.Helper()
	return NewStore(http.DefaultClient, serverURL, filepath.Join(t.TempDir(), "data", CredentialsFile), "test")
}

func TestStore_Run(t *testing.T) {
	t.Parallel()
	server := newFakeServer(t)
	store := newTestStore(t, server.URL+"/")
	require.NoError(t, store.Load())

	_, err := store.Token(t.Context())
	require.ErrorIs(t, err, ErrPending)

	go store.Run(t.Context())

	var token string
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		var err error
		token, err = store.Token(t.Context())
		assert.NoError(c, err)
	}, 15*time.Second, 50*time.Millisecond)
	assert.Equal(t, "access-1", token)
	assert.EqualValues(t, 1, server.registrations.Load())
	assert.EqualValues(t, 2, server.polls.Load())

	// Credentials persist with restricted permissions
	stat, err := os.Stat(store.path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), stat.Mode().Perm())

	reloaded := newTestStore(t, server.URL)
	reloaded.path = store.path
	require.NoError(t, reloaded.Load())
	require.NotNil(t, reloaded.creds)
	assert.Equal(t, "refresh-1", reloaded.creds.RefreshToken)

	// Credentials for a different server are ignored
	other := newTestStore(t, "https://example.com")
	other.path = store.path
	require.NoError(t, other.Load())
	assert.Nil(t, other.creds)
}

func TestStore_Token(t *testing.T) {
	t.Parallel()

	t.Run("pending includes code", func(t *testing.T) {
		t.Parallel()
		store := newTestStore(t, "https://example.com")
		store.pending = &oauth2.DeviceAuthResponse{UserCode: "ABCD-1234", VerificationURI: "https://example.com/device"}
		_, err := store.Token(t.Context())
		require.ErrorIs(t, err, ErrPending)
		assert.Contains(t, err.Error(), "ABCD-1234")
		assert.Len(t, store.wake, 1)
	})

	t.Run("refreshes and rotates", func(t *testing.T) {
		t.Parallel()
		server := newFakeServer(t)
		store := newTestStore(t, server.URL)
		require.NoError(t, store.saveLocked(&Credentials{
			URL:          server.URL,
			ClientID:     "client-1",
			TokenURL:     server.URL + "/api/oauth/token",
			AccessToken:  "access-1",
			RefreshToken: "refresh-1",
			Expiry:       time.Now().Add(30 * time.Second),
		}))

		token, err := store.Token(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "access-2", token)

		reloaded := newTestStore(t, server.URL)
		reloaded.path = store.path
		require.NoError(t, reloaded.Load())
		assert.Equal(t, "refresh-2", reloaded.creds.RefreshToken)
		assert.Equal(t, "access-2", reloaded.creds.AccessToken)
	})

	t.Run("invalidate forces refresh", func(t *testing.T) {
		t.Parallel()
		server := newFakeServer(t)
		store := newTestStore(t, server.URL)
		require.NoError(t, store.saveLocked(&Credentials{
			URL:          server.URL,
			ClientID:     "client-1",
			TokenURL:     server.URL + "/api/oauth/token",
			AccessToken:  "access-1",
			RefreshToken: "refresh-1",
			Expiry:       time.Now().Add(time.Hour),
		}))

		token, err := store.Token(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "access-1", token)

		store.Invalidate()
		token, err = store.Token(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "access-2", token)
	})

	t.Run("invalid grant clears credentials", func(t *testing.T) {
		t.Parallel()
		server := newFakeServer(t)
		store := newTestStore(t, server.URL)
		require.NoError(t, store.saveLocked(&Credentials{
			URL:          server.URL,
			ClientID:     "client-1",
			TokenURL:     server.URL + "/api/oauth/token",
			RefreshToken: "revoked",
		}))

		_, err := store.Token(t.Context())
		require.ErrorIs(t, err, ErrExpired)
		assert.Nil(t, store.creds)
		assert.NoFileExists(t, store.path)
		assert.Len(t, store.wake, 1, "device flow should be requested")
	})
}

func TestDiscover_Unsupported(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)

	_, err := Discover(t.Context(), server.Client(), server.URL)
	require.ErrorIs(t, err, ErrUnsupported)
}
