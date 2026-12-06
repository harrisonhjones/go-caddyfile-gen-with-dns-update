# caddy-gen

A small Go program that generates a [Caddyfile](https://caddyserver.com/docs/caddyfile) and an `index.html` landing page from a list of sites defined in `config.json`. Intended for a home server running Caddy as a reverse proxy, where most services are internal-only.

## How it works

- `config.json` — defines the list of subdomains, whether they're externally accessible, and their upstream addresses
- `caddyfile.tmpl` — template for the generated `Caddyfile`
- `index.html.tmpl` — template for the generated `index.html` landing page
- Both templates are embedded into the binary at compile time, so only the binary and `config.json` are needed on the server

Internal-only services use Caddy's `abort` pattern to silently drop external requests. External services are proxied without restriction by default, but individual paths can also be marked internal-only with `internal-paths`.

DNS records are synced automatically via the UniFi API when `UNIFI_API_KEY` and `UNIFI_SITE_ID` are set. If they are not set, the example (in-memory) provider is used and the required DNS records are printed at the end for manual entry.

## Configuration

`config.json` fields:

| Field | Type | Description |
|---|---|---|
| `caddy-webroot` | string | Path Caddy serves the `index.html` from (required) |
| `local-webroot` | string | Local path to write `index.html` to (required) |
| `addr` | string | IP address of the Caddy server; used as the DNS A record for all proxied sites (required) |
| `caddy-fmt` | bool | Run `caddy fmt` on the generated Caddyfile (default: true) |
| `mtls-ca` | string | Path to the CA certificate on the Caddy host used to verify client certificates. Required when any proxied site sets `mtls: true` |
| `sites` | array | List of site entries (required; see below) |

Site entry fields:

| Field | Type | Description |
|---|---|---|
| `subdomain` | string | Subdomain prefix |
| `external` | bool | Whether the site is publicly accessible |
| `addr` | string | Upstream address (`host:port`) |
| `internal-paths` | string array | Paths that remain internal-only even when `external` is true. Uses Caddy `path` matcher syntax |
| `description` | string | Optional text shown beneath the site's link on the index page |
| `manage-dns` | bool | Whether to sync a DNS record for this site (default: true) |
| `proxy` | bool | Whether to create a reverse proxy entry in the Caddyfile (default: true). Set to false to manage DNS only |
| `mtls` | bool | Require clients to present a certificate signed by `mtls-ca` (default: false) |

A site with `proxy: false` and `manage-dns: false` is a no-op and will produce a warning.

For example, this keeps an external site public except for an admin area and private API:

```json
{
  "subdomain": "app",
  "external": true,
  "addr": "192.168.0.123:8080",
  "internal-paths": ["/admin", "/admin/*", "/api/private/*"]
}
```

Paths are matched using Caddy's `path` matcher. A path such as `/admin` matches that exact path; use `/admin/*` to include everything beneath it. Requests from outside the internal CIDR to these paths are aborted before the reverse proxy handler.

### Mutual TLS (mTLS)

Set `mtls: true` on a site to require client certificates. When any proxied site uses mTLS, `mtls-ca` must be set to the CA certificate (PEM) on the Caddy host that signed the client certificates:

```json
{
  "mtls-ca": "/etc/caddy/client-ca.pem",
  "sites": [
    {
      "subdomain": "secure",
      "external": true,
      "addr": "192.168.0.123:8443",
      "mtls": true
    }
  ]
}
```

The CA file must exist on the Caddy host and be readable by Caddy. Clients must present a certificate signed by that CA; Caddy rejects connections without a valid client certificate (`require_and_verify`). Each mTLS site is emitted as an exact-host site block so its TLS client-auth policy does not affect other sites. If an mTLS site also uses `internal-paths`, those path restrictions are enforced inside its exact-host block.

Environment variables:

| Variable | Description |
|---|---|
| `UNIFI_API_KEY` | UniFi API key for DNS sync |
| `UNIFI_SITE_ID` | UniFi site ID for DNS sync |

## Development

Requires Go 1.21+.

```sh
# Generate Caddyfile and index.html locally
go run main.go
```

Edit `config.json` to add or remove routes. Edit `*.tmpl` files to change the output format.

After running, reload Caddy manually:

```sh
caddy reload
```

## Building

Cross-compile for the server (Linux/amd64):

```sh
make build-linux
```

Or for Windows:

```sh
make build-windows
```

## Deployment

Copy the binary and `config.json` to the server:

```sh
scp caddy-gen config.json user@server:/usr/local/bin/
```

Run on the server to regenerate:

```sh
caddy-gen
```

Then reload Caddy:

```sh
caddy reload
```

The generated `Caddyfile` is written to the current directory. The `index.html` is written to the path specified by `local-webroot` in `config.json`.

## License

MIT — Copyright (c) Harrison Jones <harrison@hhj.me>
