# Environment Variables

## Config

Config is the base configuration. Note that many of these envs can be overridden per-request using [query parameters](query-params.md).

 - `NIGHTSCOUT_URL` (**required**) - Nightscout base URL.
 - `NIGHTSCOUT_INSECURE_SKIP_TLS_VERIFY` - Skip Nightscout certificate verification.
 - `NIGHTSCOUT_CA_CERT_PATH` - Nightscout CA certificate file path.
 - `IMAGE_URL` - A URL that the TRMNL device can use to download the image from this app.
It can be a public URL or an internal IP address as long as the TRMNL device is on the same network.
If not set, it will be inferred based on the request host.
 - `NIGHTSCOUT_TOKEN` - Nightscout token. Using an access token is recommended instead of the API secret.
 - `NOCTURNE_OAUTH` - Connect to a [Nocturne](https://github.com/nightscout/nocturne) server using its connected apps (OAuth device flow).
If unset, this is enabled automatically when `NIGHTSCOUT_TOKEN` is empty and the server supports it.
Set to `false` to disable, e.g. to read a public Nocturne server without authorization.
When authorization is required, a URL and code will be logged. Open the URL and approve the code to continue.
Credentials are saved to `DATA_DIR`, so it should be persisted.
 - `DATA_DIR` - Directory used to store persistent data like Nocturne credentials.
Defaults to the user config directory (e.g. `~/.config/trmnl-nightscout`).
 - `LISTEN_ADDRESS` (default: `:8080`) - HTTP server bind address.
 - `TLS_CERT_PATH` - TLS cert path for HTTPS listener.
 - `TLS_KEY_PATH` - TLS key path for HTTPS listener.
 - `ACCESS_TOKEN` - Token required to access the API. If set, the value must be provided as a `token` query parameter.
 - `TRUSTED_PROXIES` (comma-separated) - Trusted reverse proxy CIDRs (e.g. `10.0.0.0/8,127.0.0.1/32`).
If set, the client IP address is read from the "X-Forwarded-For" header, skipping any trusted proxy hops.
Requests from other addresses use the connection's remote address.
 - `REAL_IP_HEADER` - Get client IP address from the "X-Real-IP" header instead of "X-Forwarded-For".
Only enable this behind a reverse proxy that overwrites that header.
If `TRUSTED_PROXIES` is set, the header is only read from those addresses.
 - `UPDATE_INTERVAL` (default: `5m`) - The interval that new readings are sent to Nightscout.
 - `FETCH_DELAY` (default: `30s`) - Time to wait before the next reading should be ready. In testing, this seems to be about 20s behind, so the default is 30s to be safe. Your results may vary.
 - `FALLBACK_INTERVAL` (default: `30s`) - Normally, readings will be fetched when ready (after ~5m). This interval will be used if the next reading time cannot be estimated due to sensor warm-up, missed readings, errors, etc.
 - Default render configuration
   - `UNIT` - Blood sugar unit. (one of: mg/dL, mmol/L)
   - `TIME_FORMAT` (default: `3:04 PM`) - Customize the time format. Use `3:04 PM` for 12-hour time or `15:04` for 24-hour. See [time](https://pkg.go.dev/time) for more details.
   - `GRAPH_DURATION` (default: `6h`) - How far back in time the graph should go.
   - `GRAPH_MIN` (default: `40`) - Minimum X-axis value.
   - `GRAPH_MAX` (default: `300`) - Maximum X-axis value.
   - `EXPAND_GRAPH_MAX` (default: `true`) - Expand the graph if readings are above the max.
   - `POINT_STROKE_RADIUS` (default: `4`) - Control the plot point stroke radius. Set to 0 to disable.
   - `HIGH_THRESHOLD` (default: `200`) - Where to draw the upper line.
   - `LOW_THRESHOLD` (default: `70`) - Where to draw the lower line.
   - `INVERT` - Render with a black background and a white foreground.
   - `INVERT_BELOW` (default: `55`) - Invert colors when below this value. (Stacks with the `INVERT` option)
   - `INVERT_ABOVE` (default: `300`) - Invert colors when above this value. (Stacks with the `INVERT` option)
   - `COLOR_MODE` (default: `2bit`) - Output color mode. 2-bit will be antialiased and dithering will be higher quality, but requires TRMNL firmware v1.6.0+. (one of 1bit, 2bit)

