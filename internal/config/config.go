package config

import (
	"net/netip"
	"time"
)

//go:generate go tool envdoc -types Config -output ../../docs/envs.md

// Config is the base configuration. Note that many of these envs can be overridden per-request using [query parameters](query-params.md).
type Config struct {
	// Nightscout base URL.
	NightscoutURL string `env:"NIGHTSCOUT_URL,required"`
	// Skip Nightscout certificate verification.
	NightscoutInsecureSkipTLSVerify bool `env:"NIGHTSCOUT_INSECURE_SKIP_TLS_VERIFY"`
	// Nightscout CA certificate file path.
	NightscoutCACertPath string `env:"NIGHTSCOUT_CA_CERT_PATH"`

	// A URL that the TRMNL device can use to download the image from this app.
	// It can be a public URL or an internal IP address as long as the TRMNL device is on the same network.
	// If not set, it will be inferred based on the request host.
	ImageURL string `env:"IMAGE_URL"`

	// Nightscout token. Using an access token is recommended instead of the API secret.
	NightscoutToken string `env:"NIGHTSCOUT_TOKEN"`
	// Connect to a [Nocturne](https://github.com/nightscout/nocturne) server using its connected apps (OAuth device flow).
	// If unset, this is enabled automatically when `NIGHTSCOUT_TOKEN` is empty and the server supports it.
	// Set to `false` to disable, e.g. to read a public Nocturne server without authorization.
	// When authorization is required, a URL and code will be logged. Open the URL and approve the code to continue.
	// Credentials are saved to `DATA_DIR`, so it should be persisted.
	NocturneOAuth *bool `env:"NOCTURNE_OAUTH"`
	// Directory used to store persistent data like Nocturne credentials.
	// Defaults to the user config directory (e.g. `~/.config/trmnl-nightscout`).
	DataDir string `env:"DATA_DIR"`

	// HTTP server bind address.
	ListenAddress string `env:"LISTEN_ADDRESS" envDefault:":8080"`
	// TLS cert path for HTTPS listener.
	TLSCertPath string `env:"TLS_CERT_PATH"`
	// TLS key path for HTTPS listener.
	TLSKeyPath string `env:"TLS_KEY_PATH"`
	// Token required to access the API. If set, the value must be provided as a `token` query parameter.
	AccessToken string `env:"ACCESS_TOKEN"`
	// Trusted reverse proxy CIDRs (e.g. `10.0.0.0/8,127.0.0.1/32`).
	// If set, the client IP address is read from the "X-Forwarded-For" header, skipping any trusted proxy hops.
	// Requests from other addresses use the connection's remote address.
	TrustedProxies []netip.Prefix `env:"TRUSTED_PROXIES"`
	// Get client IP address from the "X-Real-IP" header instead of "X-Forwarded-For".
	// Only enable this behind a reverse proxy that overwrites that header.
	// If `TRUSTED_PROXIES` is set, the header is only read from those addresses.
	RealIPHeader bool `env:"REAL_IP_HEADER"`

	// The interval that new readings are sent to Nightscout.
	UpdateInterval time.Duration `env:"UPDATE_INTERVAL" envDefault:"5m"`
	// Time to wait before the next reading should be ready. In testing, this seems to be about 20s behind, so the default is 30s to be safe. Your results may vary.
	FetchDelay time.Duration `env:"FETCH_DELAY" envDefault:"30s"`
	// Normally, readings will be fetched when ready (after ~5m). This interval will be used if the next reading time cannot be estimated due to sensor warm-up, missed readings, errors, etc.
	FallbackInterval time.Duration `env:"FALLBACK_INTERVAL" envDefault:"30s"`

	// Default render configuration
	Render Render
}
