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
| `mtls-ca` | string | Path to the CA certificate on the Caddy host used to verify client certificates. Required when `home-mtls` is true or any proxied site sets `mtls: true` |
| `home-mtls` | bool | Require a client certificate for the apex home page only (default: false). Subdomains are not affected |
| `mtls-leaf-folder` | string | Optional folder on the Caddy host of pinned client certificates (`*.pem`). When set, only those exact certificates are accepted. See [Pinning and revoking client certificates](#pinning-and-revoking-client-certificates) |
| `sites` | array | List of site entries (required; see below) |

Site entry fields:

| Field | Type | Description |
|---|---|---|
| `subdomain` | string | Subdomain prefix |
| `external` | bool | Whether the site is publicly accessible |
| `addr` | string | Upstream address (`host:port`) |
| `icon` | string | Optional icon for the index page: an `http`/`https` URL or a local image path (see [Site icons](#site-icons)) |
| `internal-paths` | string array | Paths that remain internal-only even when `external` is true. Uses Caddy `path` matcher syntax |
| `block-paths` | string array | Paths that are aborted for every client, internal or external, regardless of mTLS. Uses Caddy `path` matcher syntax |
| `allow-paths` | string array | If set, **only** these paths are proxied; every other path is aborted for every client, regardless of mTLS. Uses Caddy `path` matcher syntax |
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

Use `block-paths` when a route must be disabled for every client, including internal clients and mTLS clients:

```json
{
  "subdomain": "send",
  "external": true,
  "addr": "192.168.0.123:1443",
  "block-paths": ["/", "/login", "/api/ws", "/api/upload"]
}
```

Blocked paths are aborted unconditionally. The feature does not inspect whether mTLS is enabled. To make a route unavailable on a public hostname but available through a separate mTLS-protected hostname, put `block-paths` on the public site and leave it off the mTLS site; the mTLS site can point at the same backend. This is a route block, not an authentication mechanism.

`block-paths` is a deny-list: any path not listed, including variants such as `/login/` or a new
endpoint added by an app upgrade, is still proxied. For a public hostname that should expose only a
small part of an app, prefer `allow-paths`, which aborts every path that is not listed:

```json
{
  "subdomain": "send",
  "external": true,
  "addr": "192.168.0.123:1443",
  "allow-paths": ["/download/*", "/api/download/*", "/assets/*"]
}
```

Checks run in this order: `block-paths`, then `allow-paths`, then `internal-paths`, so a path must
pass all three to reach the backend. Like `block-paths`, this is a route restriction, not
authentication. Pair the public site with a separate mTLS site on the same backend for full access.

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

The CA file must exist on the Caddy host and be readable by Caddy. Clients must present a certificate signed by that CA; Caddy rejects connections without a valid client certificate (`require_and_verify`). Each mTLS site is emitted as an exact-host site block so its TLS client-auth policy does not affect other sites. If an mTLS site also uses `internal-paths` or `block-paths`, those restrictions are enforced inside its exact-host block.

### Home-page mTLS

Set `home-mtls: true` to protect only the apex home page (`5058cl.hhj.me`), without requiring mTLS on any subdomain:

```json
{
  "home-mtls": true,
  "mtls-ca": "/etc/caddy/root.crt",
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

When enabled, the generator emits an exact-host block for `5058cl.hhj.me` with `client_auth` and removes the apex from the wildcard block. The wildcard block continues to serve subdomains, and their mTLS behavior is unchanged. The home page's exact-host block requires a valid client certificate from both internal and external clients.

Without `home-mtls`, the home page keeps its existing behavior: it is served without a client certificate to internal clients and aborted for external clients.

On the generated index page, a green closed-lock icon marks a site with `mtls: true`. An amber open-lock icon marks a site that does not use mTLS. Hovering the icon shows its status.

### Client certificates

`scripts/create-client-cert.sh` creates a client certificate signed by Caddy's local **root** CA, verifies it, and exports a PKCS#12 bundle for the client device. It uses the root CA rather than Caddy's short-lived intermediate so the client certificate remains usable after intermediate rotation.

```sh
CA_DIR=/data/caddy/pki/authorities/local \
OUT_DIR=/tmp/client-certs \
./scripts/create-client-cert.sh hhjones-gka6
```

The hostname argument is lowercased and used in the output filenames: `client-hhjones-gka6.key`, `.csr`, `.crt`, and `.p12`. If omitted, the local machine's hostname is used. The script requires `openssl` and read access to `root.crt` and `root.key` in `CA_DIR`.

Optional environment variables:

| Variable | Default | Description |
|---|---|---|
| `CA_DIR` | `/data/caddy/pki/authorities/local` | Directory containing Caddy's `root.crt` and `root.key` |
| `OUT_DIR` | `./client-certs` | Directory for generated client files |
| `CN` | `5058cl.hhj.me` | Common name placed in the client certificate |
| `DAYS` | `365` | Certificate validity period |
| `FORCE` | unset | Set to `1` to replace existing client files |
| `LEAF_DIR` | unset | Pin the new certificate by copying it to `LEAF_DIR/client-<hostname>.pem` (host path of `mtls-leaf-folder`) |

Import the resulting `.p12` file into the client's browser or operating-system certificate store. It contains the client private key and is protected by the export password you choose. Keep `root.key`, `intermediate.key`, and the client private key secure; only the `.p12` file needs to be copied to the client device. Run the script on a machine with `openssl` and read access to the CA files; if `/data/caddy/...` is only visible inside the Caddy container, point `CA_DIR` at the corresponding host mount or run it in an environment that has `openssl`.

### Pinning and revoking client certificates

By default Caddy accepts **every** certificate signed by `mtls-ca`, so a lost device's certificate
stays valid until it expires. Set `mtls-leaf-folder` to a folder on the Caddy host to make Caddy
accept only the client certificates in that folder:

```json
{
  "mtls-ca": "/data/caddy/pki/authorities/local/root.crt",
  "mtls-leaf-folder": "/data/caddy/mtls-clients"
}
```

Every `client_auth` block (mTLS sites and `home-mtls`) then also gets:

```
verifier leaf {
    folder /data/caddy/mtls-clients
}
```

A client must pass **both** checks: its certificate is signed by `mtls-ca`, **and** it is an exact
copy of a certificate in the folder.

- **Pin a device:** copy its certificate (PEM) into the folder as `<name>.pem`, or run
  `create-client-cert.sh` with `LEAF_DIR` set to the host path of the folder.
- **Revoke a device:** delete its `.pem` from the folder.
- **Apply either change:** `caddy reload --force`. Certificates are read only when the config
  loads, and a plain `caddy reload` is **skipped** when the Caddyfile hasn't changed, so without
  `--force` a revoked certificate keeps working.

Notes:
- Only files ending in **`.pem`** are read (one certificate per file; subfolders are included).
  Other files, such as `.crt` files, are ignored.
- An empty folder rejects every client (fails closed). Pin your existing certificates before
  turning this on.
- Requires a Caddy version with the `leaf` client-auth verifier (verified on v2.11.9).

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
