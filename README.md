# caddy-gen

A small Go program that generates a [Caddyfile](https://caddyserver.com/docs/caddyfile) and an `index.html` landing page from a list of sites defined in `config.json`. Intended for a home server running Caddy as a reverse proxy, where most services are internal-only.

## How it works

- `config.json` — defines the list of subdomains, whether they're externally accessible, and their upstream addresses
- `caddyfile.tmpl` — template for the generated `Caddyfile`
- `index.html.tmpl` — template for the generated `index.html` landing page
- Both templates are embedded into the binary at compile time, so only the binary and `config.json` are needed on the server. If local icons are configured, their source images must also be readable at generation time; the copies under `icons/` are what Caddy serves

Internal-only services use Caddy's `abort` pattern to silently drop external requests. External services are proxied without restriction by default, but individual paths can also be marked internal-only with `internal-paths`.

The generated `index.html` lists links alphabetically by subdomain (case-insensitively) within the External and Internal groups. `config.json` order is preserved for Caddyfile generation and DNS sync.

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
| `icon` | string | Optional icon for the index page: an `http`/`https` URL or a local image path (see [Site icons](#site-icons)) |
| `internal-paths` | string array | Paths that remain internal-only even when `external` is true. Uses Caddy `path` matcher syntax |
| `mtls-only-paths` | string array | Paths that external clients may access only with a valid client certificate. Uses Caddy `path` matcher syntax; internal clients do not need a certificate |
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

### mTLS-only paths

`mtls-only-paths` lets an external site keep most routes public while requiring a client certificate for specific paths. It uses the same Caddy `path` matcher syntax as `internal-paths`:

```json
{
  "mtls-ca": "/etc/caddy/root.crt",
  "sites": [
    {
      "subdomain": "send",
      "external": true,
      "addr": "192.168.0.123:1443",
      "internal-paths": ["/admin"],
      "mtls-only-paths": ["/", "/login", "/api/ws", "/api/upload"]
    }
  ]
}
```

For a matching path, requests from the internal CIDR are allowed without a certificate, while requests from elsewhere must present a valid certificate signed by `mtls-ca`. All other paths remain public. A path listed in both `internal-paths` and `mtls-only-paths` is internal-only: a client certificate does not grant external access.

For Send, keep download routes such as `/download/*` out of both lists so recipients can download without a client certificate.

A site cannot set both `mtls: true` and `mtls-only-paths`; the former requires a certificate for every route, while the latter protects only the listed routes. `mtls-ca` is required when either option is used.

Per-route mTLS is implemented with Caddy's `verify_if_given` mode and an HTTP-layer check. Because TLS client authentication begins during the handshake, Caddy asks for a certificate on every connection to the host. Browsers may therefore prompt for a certificate even on public routes; clients without one can still use the unprotected paths. A client that presents an invalid or untrusted certificate is rejected during the handshake. This is a TLS-level limitation, not an application login.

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
### Site icons

The optional `icon` field adds a small image next to the site's link on the generated index page. It accepts either an HTTP(S) URL or a local image path:

```json
{
  "subdomain": "docs",
  "external": true,
  "addr": "192.168.0.123:8080",
  "icon": "https://cdn.example.com/icons/docs.png"
}
```

```json
{
  "subdomain": "photos",
  "external": false,
  "addr": "192.168.0.123:2345",
  "icon": "assets/photos.png"
}
```

- **URL icons** (`http://` or `https://`) are used directly as the image source and are not downloaded or copied. Only configure URLs whose scheme and host you trust.
- **Local icons** may use an absolute path or a path relative to the directory containing `config.json`. The source must be a non-empty regular file with one of these extensions: `.apng`, `.avif`, `.bmp`, `.gif`, `.ico`, `.jpeg`, `.jpg`, `.png`, `.svg`, or `.webp`.
- During generation, each local image is copied into `<local-webroot>/icons/`. The filename is derived from a sanitized form of the subdomain plus the source extension (for example, `docs.png`), and the page references it as the relative URL `icons/docs.png`. The `icons` directory is created automatically, and existing generated icons are replaced on the next run.
- Missing files, directories, empty files, and unsupported extensions produce an error instead of an invalid index page. Icon filenames cannot escape the `icons` directory.
- Icons are rendered only for sites that are shown on the index page; icon configuration has no effect on the generated Caddyfile.
- The rendered URL is stored in an internal `IconURL` field. It is not a supported `config.json` field and cannot be supplied directly.

**Privacy note:** when a site uses an external icon URL, every visitor's browser contacts that third-party host to load the image, which can expose the visitor's IP address, user agent, and related request metadata. Use a local icon instead if you do not want that third-party request.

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
