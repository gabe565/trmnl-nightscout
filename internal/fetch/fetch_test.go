package fetch

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gabe565.com/trmnl-nightscout/internal/config"
	"gabe565.com/trmnl-nightscout/internal/nightscout"
	"gabe565.com/trmnl-nightscout/internal/nightscout/testproperties"
	"gabe565.com/trmnl-nightscout/internal/oauth"
	"github.com/hhsnopek/etag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFetch_Do(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/entries.json":
			_, _ = w.Write([]byte("[]"))
		default:
			etag := etag.Generate(testproperties.JSON, true)

			if reqEtag := r.Header.Get("If-None-Match"); reqEtag == etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}

			w.Header().Set("ETag", etag)
			_, _ = w.Write(testproperties.JSON)
		}
	}))

	t.Cleanup(server.Close)

	type fields struct {
		config         *config.Config
		tokenChecksum  string
		propertiesEtag string
		entriesEtag    string //nolint:unused
	}
	type args struct {
		ctx context.Context
	}
	tests := []struct {
		name               string
		fields             fields
		args               args
		want               *Response
		wantPropertiesEtag string
		wantEntriesEtag    string
		wantErr            require.ErrorAssertionFunc
	}{
		{
			"no url",
			fields{config: &config.Config{UpdateInterval: 5 * time.Minute}},
			args{t.Context()},
			nil,
			"", "",
			require.Error,
		},
		{
			"success",
			fields{config: &config.Config{NightscoutURL: server.URL, UpdateInterval: 5 * time.Minute}},
			args{t.Context()},
			&Response{Properties: testproperties.Properties, Entries: []nightscout.SGVv1{}},
			testproperties.Etag, "",
			require.NoError,
		},
		{
			"same etag",
			fields{
				config:         &config.Config{NightscoutURL: server.URL, UpdateInterval: 5 * time.Minute},
				propertiesEtag: testproperties.Etag,
			},
			args{t.Context()},
			nil,
			testproperties.Etag, "",
			require.Error,
		},
		{
			"different etag",
			fields{
				config:         &config.Config{NightscoutURL: server.URL, UpdateInterval: 5 * time.Minute},
				propertiesEtag: etag.Generate([]byte("test"), true),
			},
			args{t.Context()},
			&Response{Properties: testproperties.Properties, Entries: []nightscout.SGVv1{}},
			testproperties.Etag, "",
			require.NoError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := New(tt.fields.config)
			require.NoError(t, err)

			f.tokenChecksum = tt.fields.tokenChecksum
			f.propertiesEtag = tt.fields.propertiesEtag

			got, err := f.Do(tt.args.ctx)
			tt.wantErr(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantPropertiesEtag, f.propertiesEtag)
			assert.Equal(t, tt.wantEntriesEtag, f.entriesEtag)
		})
	}
}

func TestFetch_Do_OAuth(t *testing.T) {
	var authHeaders []string
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/oauth/token" {
			mu.Lock()
			authHeaders = append(authHeaders, r.Header.Get("Authorization"))
			mu.Unlock()
		}
		assert.Empty(t, r.Header.Get("Api-Secret"))
		switch r.URL.Path {
		case "/api/oauth/token":
			// Saved credentials have no access token, so one is fetched on the first request
			assert.Equal(t, "refresh_token", r.FormValue("grant_type"))
			assert.Equal(t, "refresh-1", r.FormValue("refresh_token"))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(
				[]byte(
					`{"access_token":"access-1","token_type":"Bearer","expires_in":900,"refresh_token":"refresh-2"}`,
				),
			)
			return
		case "/api/v1/entries.json":
			_, _ = w.Write([]byte("[]"))
		default:
			_, _ = w.Write(testproperties.JSON)
		}
	}))
	t.Cleanup(server.Close)

	dataDir := t.TempDir()
	creds, err := json.Marshal(oauth.Credentials{
		URL:          server.URL,
		TokenURL:     server.URL + "/api/oauth/token",
		RefreshToken: "refresh-1",
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dataDir, oauth.CredentialsFile), creds, 0o600))

	// Saved credentials skip detection
	f, err := New(&config.Config{
		NightscoutURL:  server.URL,
		DataDir:        dataDir,
		UpdateInterval: 5 * time.Minute,
	})
	require.NoError(t, err)
	require.NotNil(t, f.OAuth())

	_, err = f.Do(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []string{"Bearer access-1", "Bearer access-1"}, authHeaders)
}

func TestFetch_Do_OAuthPending(t *testing.T) {
	f, err := New(&config.Config{
		NightscoutURL:  "https://example.com",
		NocturneOAuth:  new(true),
		DataDir:        t.TempDir(),
		UpdateInterval: 5 * time.Minute,
	})
	require.NoError(t, err)

	_, err = f.Do(t.Context())
	require.ErrorIs(t, err, oauth.ErrPending)
}

func TestFetch_detectOAuth(t *testing.T) {
	nocturne := http.NewServeMux()
	nocturne.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"token_endpoint": "/api/oauth/token",
			"device_authorization_endpoint": "/api/oauth/device",
			"registration_endpoint": "/api/oauth/register"
		}`))
	})
	nocturneServer := httptest.NewServer(nocturne)
	t.Cleanup(nocturneServer.Close)

	nightscoutServer := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(nightscoutServer.Close)

	tests := []struct {
		name         string
		conf         config.Config
		wantDetected bool
		wantOAuth    bool
		wantErr      require.ErrorAssertionFunc
	}{
		{"nocturne", config.Config{NightscoutURL: nocturneServer.URL}, true, true, require.NoError},
		{"nightscout", config.Config{NightscoutURL: nightscoutServer.URL}, true, false, require.NoError},
		{
			"token skips detection",
			config.Config{NightscoutURL: nocturneServer.URL, NightscoutToken: "token"},
			true, false, require.NoError,
		},
		{
			"disabled",
			config.Config{NightscoutURL: nocturneServer.URL, NocturneOAuth: new(false)},
			true, false, require.NoError,
		},
		{
			"forced",
			config.Config{NightscoutURL: nightscoutServer.URL, NocturneOAuth: new(true)},
			true,
			true,
			require.NoError,
		},
		{"network error retries", config.Config{NightscoutURL: "http://127.0.0.1:1"}, false, false, require.Error},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.conf.DataDir = t.TempDir()
			f, err := New(&tt.conf)
			require.NoError(t, err)

			tt.wantErr(t, f.detectOAuth(t.Context()))
			assert.Equal(t, tt.wantDetected, f.detected)
			assert.Equal(t, tt.wantOAuth, f.useOAuth)
		})
	}
}
