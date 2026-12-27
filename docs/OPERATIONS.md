# Self-hosting and operations

Start with the [local quick start](../README.md#quick-start) to try the forum. This guide covers configuration, administrator access, and running gobb in production.

## Configuration

Build the binary with Go 1.27.5 or newer and Make. Use the actual public origin as `BASE_URL` when running behind a reverse proxy.

```sh
make build
ADDR=127.0.0.1:8080 BASE_URL=https://forum.example.com ./bin/server
```

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADDR` | `:8080` | Listen address. Use `127.0.0.1:8080` for a loopback-only server. |
| `BASE_URL` | `http://127.0.0.1:8080` | Public origin for canonical and email links, Origin/Referer CSRF checks, HSTS, and Secure cookie naming. Use an absolute HTTP(S) origin without path, query, fragment, or userinfo. |
| `DATABASE_DRIVER` | `sqlite` | `sqlite` or `postgres` (PostgreSQL 19+). |
| `DATABASE_URL` | `file:<DATA_DIR>/gobb.db` | Database DSN. When unset for SQLite, the database lives at `DATA_DIR/gobb.db`; PostgreSQL requires a `postgres://` or `postgresql://` URL. |
| `DATA_DIR` | `./data` | Runtime data root for the default SQLite database, `uploads/`, `avatars/`, and generated secret material. Must be owned by the server user with mode `0700`; startup creates it if needed and fails if it is accessible to group/others. |
| `APP_SECRET` | generated in `DATA_DIR` | HMAC secret for CSRF tokens and signed flash cookies (at least 32 bytes). If unset, a persistent `app_secret` file is created with mode `0600`. |
| `AUTO_MIGRATE` | `true` | Apply embedded forum migrations when the server or `create-admin` starts. Auth-owned migrations always run when the auth service opens. |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM`, `SMTP_TLS` | unset / `587` / `false` | Outbound account email settings. Empty `SMTP_HOST` disables delivery and logs email links to stderr (development only). `SMTP_TLS=true` uses implicit TLS (for example port 465); `false` uses opportunistic STARTTLS. |
| `MAX_UPLOAD_BYTES` | `10485760` | Process-wide per-file upload cap. Attachments and avatars are also bounded by their site settings (`min(MAX_UPLOAD_BYTES, setting)`). |
| `TRUSTED_PROXIES` | unset | Comma-separated IP addresses/CIDRs trusted for `X-Forwarded-For` / `X-Real-IP` client IP resolution (rate limits, IP bans). Empty ignores forwarding headers. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, or `error`. |

Set `ADDR` and `BASE_URL` when changing the local port. For deployment, use the public origin even when a proxy forwards requests to a different listen address.

## Bootstrap the first administrator

No administrator account is seeded automatically. Create one from the command
line (the command opens the auth service and applies auth migrations, applies
pending forum migrations when `AUTO_MIGRATE` is enabled, and always applies
system seeds using the same environment and `DATA_DIR`/`DATABASE_*`
configuration as the server):

```sh
./bin/server create-admin
```

The command prompts for username, email, and password with hidden password
input and validates them with the same rules as registration. It creates a
verified account, assigns the `admin` auth role and Administrators group
membership, records an `admin.create` audit entry, and revokes the temporary
registration session.

For automation or headless environments, pass flags or environment variables
(flags take precedence; environment variables avoid exposing the password in
process listings):

```sh
ADMIN_USERNAME=admin ADMIN_EMAIL=admin@example.com ADMIN_PASSWORD='choose-a-strong-password' ./bin/server create-admin
./bin/server create-admin --username admin --email admin@example.com --password 'choose-a-strong-password'
```

Duplicate emails or usernames fail with a clear error and do not create a
partial admin.

### Recover an existing administrator account

If the account still has the Administrator role and you forgot the password,
use **Forgot password** at `/forgot-password` with the account's email address.
If no administrator can access the board after a demotion or ban, recover the
original account as follows.

1. Run `./bin/server create-admin` on the host with the live board's database
   and data directory settings. Use a fresh username and email address you
   control for this temporary administrator.
2. Sign in as the temporary administrator and open **Administration → Bans**.
   Revoke any active user or email bans on the original account. If an IP ban
   blocks access from your network, sign in from an unaffected network and
   review the IP ban there.
3. In **Administration → Users**, open the original account and set its role
   to **Administrator**. This also restores Administrators group membership.
   Use **Forgot password** if you need to reset that account's password.
4. Sign in as the original account and confirm you can open `/admin`. From
   that account, set the temporary account's role to **User** and revoke its
   sessions from the user detail page.

## Deployment and operations

The server is a single Go binary with embedded views, migrations, and assets. It listens on `ADDR` and does not terminate TLS itself; on public HTTPS deployments, put it behind a TLS-terminating reverse proxy. Startup opens the auth service first (which always applies auth-owned migrations), applies embedded forum migrations when `AUTO_MIGRATE=true`, applies idempotent system seeds, prepares storage directories, and cleans up expired pending uploads. `SIGINT`/`SIGTERM` trigger graceful HTTP shutdown; `/healthz` returns `ok` when the database ping succeeds and HTTP 503 otherwise.

### Reverse proxy and public URL

- Set `BASE_URL` to the exact public origin (for example `https://forum.example.com`) and keep `ADDR` on a loopback or private interface behind the proxy. `BASE_URL` is used for canonical and email links, CSRF `Origin`/`Referer` validation, HSTS when HTTPS, and secure cookie naming (`__Host-` prefix when `BASE_URL` is HTTPS).
- Terminate TLS at the proxy and forward the public host. The application compares the browser's `Origin` or `Referer` header with `BASE_URL` on state-changing requests.
- Set `TRUSTED_PROXIES` to only the proxy's IPs/CIDRs so `X-Forwarded-For`/`X-Real-IP` can be trusted for rate limits and IP bans. Do not expose the backend listener to untrusted clients while trusting proxy headers.
- Allow a reverse proxy request-body limit at least as large as the multipart upload budget: `MAX_UPLOAD_BYTES * (uploads.max_attachments_per_post + 1) + 1 MiB` (about 61 MiB with the defaults, with the attachment count capped at 100 when computing the budget). The budget is calculated at startup, so restart after raising `uploads.max_attachments_per_post`. Plain form submissions are limited to 2 MiB.
- Datastar responses use `text/event-stream`. If the proxy buffers responses, disable response buffering for application routes so patches arrive promptly.

### SQLite and PostgreSQL

- **SQLite** is the zero-config default and is intended for one server process per database. Run a single server instance against a given SQLite file; do not share the file between instances. Back up the database (including WAL state) and `DATA_DIR` together.
- **PostgreSQL 19+** requires `DATABASE_DRIVER=postgres` and a `postgres://` or `postgresql://` `DATABASE_URL`. PostgreSQL 19 is the supported baseline (the auth package relies on `uuidv7()`); older versions are unsupported. Attachments/avatars still live on local disk under `DATA_DIR`, and rate-limit state is in-process, so run one application instance per installation with `DATA_DIR` on persistent storage.

### Backups

Back up the database, uploaded media, and cookie-signing secret as a consistent set:

- the database (`DATA_DIR/gobb.db` for SQLite, or a PostgreSQL dump);
- `DATA_DIR/uploads/` and `DATA_DIR/avatars/`;
- `DATA_DIR/app_secret` if `APP_SECRET` is not supplied from an external secret store.

For SQLite, use SQLite's online backup so the copy includes committed WAL pages, or stop the server before copying files:

```sh
sqlite3 data/gobb.db ".backup 'backup/gobb.db'"
```

If copying manually, stop the server first and copy `gobb.db` together with any `gobb.db-wal` and `gobb.db-shm` files; copying only the main file from a live WAL database can produce a stale or corrupt snapshot.

For PostgreSQL, create a custom-format dump and restore it into an empty database with your normal procedure, for example:

```sh
pg_dump --format=custom --file=gobb.dump "$DATABASE_URL"
pg_restore --clean --if-exists --no-owner --dbname "$DATABASE_URL" gobb.dump
```

Restore the matching `uploads/` and `avatars/` directories and `app_secret` with the database snapshot. Missing media leaves attachment/avatar rows without files; missing `app_secret` invalidates existing CSRF and flash cookies. Protect backups like production secrets: they contain password hashes, session/token records, uploaded content, and the secret.

### Upgrades and maintenance

- Back up before upgrading. Migrations are forward-only. The auth package applies its own embedded migrations whenever it opens; forum migrations from `db/migrations/{sqlite,postgres}` run automatically at startup (and by `create-admin`) when `AUTO_MIGRATE=true`. There is no separate `migrate` subcommand; with `AUTO_MIGRATE=false`, apply the forum goose migrations externally before starting the new binary.
- `/admin/maintenance` provides audited actions to rebuild the search index, recount forum/topic/user counters and last-post pointers, and clean expired pending uploads and untracked attachment files older than 24 hours. Startup also runs attachment cleanup and removes leftover temporary files from storage buckets without an active writer. Failed attachment deletions are retried on subsequent cleanups.

### Security notes

- **TLS and cookies:** Serve `BASE_URL` over HTTPS in production. With an HTTPS `BASE_URL`, cookies are `HttpOnly`, `SameSite=Lax`, `Secure`, and use the `__Host-` prefix (`__Host-gobb_session`, `__Host-gobb_csrf`, `__Host-gobb_flash`, `__Host-gobb_guest`, `__Host-gobb_theme`), and `Strict-Transport-Security: max-age=31536000` is sent. The proxy must preserve HTTPS as the public origin.
- **Headers and CSP:** Responses include `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: same-origin`, `Permissions-Policy: camera=(), microphone=(), geolocation=()`, and a strict per-request nonce CSP: `default-src 'none'; script-src 'self' 'nonce-...'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'`. There is no `unsafe-inline` or `unsafe-eval`, and inline styles are not allowed.
- **CSRF and caching:** State-changing requests validate a signed double-submit CSRF cookie against a hidden form field or `X-CSRF-Token`, plus same-origin `Origin`/`Referer` when present. Authenticated HTML and account/admin/search/report pages send `Cache-Control: private, no-store`; guest HTML sends `no-cache` with `Vary: Cookie` because it embeds per-cookie theme state.
- **Email and tokens:** With SMTP configured, message bodies and tokens are never logged. With `SMTP_HOST` empty, the development mailer logs verification/reset/email-change links including tokens to stderr — never run a public deployment without SMTP. Links use `BASE_URL`, so it must be the public origin.
- **Uploads:** Attachments and avatars are content-sniffed and allowlisted, size/dimension bounded, re-encoded where applicable, stored under `DATA_DIR` outside the embedded asset tree with random opaque keys, and served with `nosniff` and safe `Content-Disposition`. Attachment downloads re-check visibility of the owning post/topic/forum, and request bodies are size-limited before form parsing.
- **Rate limits and bans:** Limits are in-process fixed-window counters keyed per authenticated user or client IP; they reset on restart and are not shared between processes. Configure `TRUSTED_PROXIES` only for your reverse proxy so IP-based limits and bans cannot be bypassed with spoofed forwarding headers.
- **Secrets and file permissions:** Keep `APP_SECRET`, SMTP credentials, database credentials, and `DATA_DIR` out of version control and readable only by the service user. `DATA_DIR` must be mode `0700` and `app_secret` mode `0600`; the server fails fast if either is accessible to group/others.
