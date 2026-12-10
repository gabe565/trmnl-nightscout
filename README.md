# TRMNL Nightscout

TRMNL Nightscout fetches blood sugar data from [Nightscout](https://github.com/nightscout/cgm-remote-monitor) and renders an image intended to be displayed using the [Redirect plugin](https://help.usetrmnl.com/en/articles/11035846-redirect-plugin) on a [TRMNL](https://usetrmnl.com) device. The server periodically fetches readings from a Nightscout instance, generates a graph along with the latest glucose value and direction, then exposes the result as a PNG image.

## Features
- Render latest blood sugar, direction, delta, and a graph to a TRMNL device.
- Updated as soon as a new reading is available, typically every 5 minutes.
- Invert colors when too low or high.
- Supports mg/dL and mmol/L.
- Require an access token to protect your data.
- Link to [Nocturne](https://github.com/nightscout/nocturne) servers with Connected Apps, no token required.
- Customize the time format and graph parameters.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/preview_dark.png">
    <img src="assets/preview_light.png" alt="TRMNL Nightscout preview">
  </picture>
</p>

## Usage

TRMNL Nightscout is configured entirely via environment variables. The most important settings are the Nightscout URL and the public image URL. See [`docs/envs.md`](docs/envs.md) for the full list of environment variables. A minimal example:

```bash
docker run -d \
  -e NIGHTSCOUT_URL="https://my-nightscout-url" \
  -e IMAGE_URL="http://my-trmnl-nightscout-host-port" \
  -p 8080:8080 \
  ghcr.io/gabe565/trmnl-nightscout
```

Once running, the JSON endpoint at `/` must be publicly available. TRMNL's Redirect plugin will use this endpoint to get the image URL and to check if a new image is available.

The image endpoint is `/image.png` and does not need to be publicly available. `IMAGE_URL` must be set to a URL that the TRMNL device can use to connect to trmnl-nightscout. It can be a public URL or an internal IP address as long as the TRMNL device is on the same network.

Once this app is running, configure the TRMNL Redirect plugin with the Web Address set to your public JSON endpoint. If you opt to set an `ACCESS_TOKEN`, add this to the TRMNL Redirect URL as a `token` query parameter.  
For example, you could set the TRMNL Web Address to `https://my-trmnl-nightscout.example.com/?token=my-token`.

See [`docs/query-params.md`](docs/query-params.md) for the full list of query parameters.

### Nocturne

If your server runs [Nocturne](https://github.com/nightscout/nocturne) and `NIGHTSCOUT_TOKEN` is not set, it is detected automatically and this app links itself via Nocturne's Connected Apps, so no token needs to be created. Mount a volume at `/data` so the credentials survive restarts:

```bash
docker run -d \
  -e NIGHTSCOUT_URL="https://my-nocturne-url" \
  -e IMAGE_URL="http://my-trmnl-nightscout-host-port" \
  -v trmnl-nightscout:/data \
  -p 8080:8080 \
  ghcr.io/gabe565/trmnl-nightscout
```

On first start, a URL and code will be logged. Open the URL and approve the code in Nocturne. If the code expires or the connection is later revoked, a new code is logged automatically. To read a public Nocturne server without linking it, set `NOCTURNE_OAUTH=false`.

Each instance needs its own data directory. Nocturne rotates the refresh token on every use and revokes the connection if an old one is reused, so instances that share credentials will disconnect each other.
