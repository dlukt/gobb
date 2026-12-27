# gobb

gobb is a self-hosted, single-tenant community forum built with server-rendered templ views, progressive Datastar enhancements, reusable shadcn-templ components, sqlc, and SQLite/PostgreSQL storage. Go embeds the views, migrations, and browser assets into one binary.

It includes categories and forums (with two-level subforums), topics and posts, Markdown with live preview, moderation and reports, groups and permissions, private messages, subscriptions/bookmarks/notifications, full-text search, attachments and avatars, member profiles and settings, and an audited admin panel. See [docs/SPEC.md](docs/SPEC.md) for the full feature, route, data model, and configuration specification. The `/members` route is reserved for a future member directory and currently serves an HTTP 501 placeholder.

## Quick start

Install Go 1.27.5 or newer and Make. The templ, shadcn-templ, Air, and sqlc CLIs are pinned Go tools.

Run the local server with the zero-config SQLite defaults:

```sh
make test
make dev
```

Open [the home page](http://127.0.0.1:8080/) or check `/healthz` for `ok`.

On a new installation, the board index opens with a Community category, a General Discussion forum, and a pinned welcome topic. The welcome post is attributed to the built-in `Board.Team` author, which has no sign-in credentials. Administrators can edit the starter content through the board and admin panel.

For a new project created from this template:

```sh
make init
make dev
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

```sh
make build
ADDR=:8080 BASE_URL=https://example.com ./bin/server
```

### Configuration notes

- **Data directory:** `DATA_DIR` holds the default SQLite database (`gobb.db` plus WAL/SHM files), `uploads/`, `avatars/`, and the generated `app_secret`. The server and `create-admin` create these directories with owner-only permissions and refuse group/world-accessible `DATA_DIR` or `app_secret` paths. Run both commands as the same OS user and point them at the same `DATA_DIR`/database.
- **SMTP:** set `SMTP_HOST`, `SMTP_PORT`, `SMTP_FROM`, and credentials for production delivery. `SMTP_TLS=true` selects implicit TLS (typically port 465); `SMTP_TLS=false` uses opportunistic STARTTLS (typically port 587). When both `SMTP_USER` and `SMTP_PASS` are set, SMTP authentication auto-discovers supported mechanisms. `SMTP_FROM` falls back to `SMTP_USER` if unset, and SMTP delivery fails if neither is configured. Only account emails are sent (verification, password reset, email change confirmation/alert); links are built from `BASE_URL`. With `SMTP_HOST` empty, the development mailer logs full links including tokens to the process log at `info` level.
- **Uploads and avatars:** attachments are content-sniffed and restricted to JPEG, PNG, GIF, WebP, PDF, plain text, and ZIP; images are validated/re-encoded with source-dimension, pixel, and animation-frame caps. Avatars accept JPEG, PNG, GIF, and WebP, are scaled within `uploads.avatar_max_dimension` (default 256 px, preserving aspect ratio, no upscaling), and are stored as PNG. Files are written atomically under `DATA_DIR/uploads` or `DATA_DIR/avatars` with random keys and owner-only permissions. Effective per-file caps are `min(MAX_UPLOAD_BYTES, uploads.max_attachment_bytes)` for attachments and `min(MAX_UPLOAD_BYTES, uploads.avatar_max_bytes)` for avatars; `uploads.max_attachments_per_post` defaults to 5 and uploads are rate-limited by `rate_limit.uploads_per_hour`. Pending uploads older than 24 hours are removed at startup and by the admin maintenance action.
- **Trusted proxies:** `TRUSTED_PROXIES` accepts individual IPs and CIDRs. Forwarding headers are considered only when the direct peer address is trusted; `X-Forwarded-For` is walked right-to-left while skipping trusted hops, then `X-Real-IP` is used as a fallback. Never trust broad or public CIDRs or clients could spoof IP-based rate limits and bans.
- **Site settings:** the remaining configurable limits and toggles (registration, email verification requirement, pagination, posting flood/edit window, rate limits, upload/profile limits, locale, Markdown, and search) are stored in `site_settings` and editable at `/admin/settings`; defaults are documented in [docs/SPEC.md](docs/SPEC.md) §13.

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

## Configure a new project

Create a repository with GitHub’s **Use this template** button or clone this repository into a new project. From the root of a fresh Git checkout, initialize it with Make, Bash, Git and Go installed:

```sh
make init
make dev
```

Enter your new Go module path when prompted, or pass it directly:

```sh
make init MODULE=your-org/your-project
# or use a full module path, including a different Git host:
make init MODULE=git.example.com/your-org/your-project
```

The GitHub shorthand expands to `github.com/your-org/your-project`. The initializer replaces the original module path throughout tracked text files, including `go.mod`, Go and templ imports, generated Go files, and `components.json`. It ignores binary and untracked files and the initializer script itself.

The Make target then regenerates templ output, reconciles Go dependencies, runs the Go tests and production HTTP smoke test, and prints a Git diff summary. No Git remotes are changed and nothing is committed. If a build or test fails after the module path has been replaced, fix the error and rerun `make init` with the same module path to resume. A different module path is rejected after initialization.

Default site settings (site name/tagline, registration and verification toggles, pagination, rate limits, upload/profile limits, locale, and search bounds) are seeded from `internal/seed/seed.go` and documented in `docs/SPEC.md` §13. Update the page content in `internal/views/pages/home.templ` and the document language in `internal/views/layouts/base.templ` as needed. Set `ADDR` and `BASE_URL` for your environment. Review your changes with `git diff` before committing.

## Project layout

| Path | Purpose |
| --- | --- |
| `cmd/server` | Server entry point, `create-admin` CLI, wiring, and listener |
| `internal/config` | Environment configuration, validation, data directory preparation, and secret persistence |
| `internal/database` | SQLite/PostgreSQL connections and embedded goose migrations |
| `internal/auth` | External auth adapter: cookie sessions, CSRF, templ mailer, viewer middleware, and service wiring |
| `internal/admin` | Admin services: bootstrap creator, board structure, groups, users, ranks, bans, settings, audit log, and maintenance |
| `internal/forum` | Board authorization resolution, write/edit/moderation, community features, PMs, media validation, and viewer-filtered read services |
| `internal/search` | Search normalization, dialect-specific PostgreSQL/SQLite index adapters, transactional index sync, and excerpts |
| `internal/storage` | Local-disk attachment/avatar storage behind an interface with atomic writes and path-safe random keys |
| `internal/markdown` | Goldmark GFM rendering, strict HTML sanitization, mention hooks, and plain-text extraction |
| `internal/ratelimit` | In-process fixed-window per-key rate limiter |
| `internal/clientip` | Effective client IP resolution honoring trusted proxy prefixes |
| `internal/seed` | System defaults and the one-time starter board |
| `internal/store` | Dialect-independent store interfaces plus SQLite/PostgreSQL implementations and shared behavior tests |
| `internal/testdb` | Isolated SQLite/PostgreSQL test database harness |
| `internal/testboard` | Deterministic seeded board content fixture for tests and development helpers (never used by production seeding) |
| `db` | Embedded migrations plus sqlc schema and query source files |
| `internal/http` | Routes, handlers, security headers, flash messages, and asset serving |
| `internal/views` | templ page, layout, partial, and email template sources |
| `internal/datastar` | Request parsing and HTML/SSE response helpers for Datastar endpoints |
| `components` | Reusable alert, aspect ratio, button, card, dialog, dropdown menu, input, label, tooltip, and icon components |
| `assets` | Embedded CSS, browser scripts, and optional Datastar extensions |
| `tests/e2e` | Production binary workflow and smoke tests |

The base layout loads the local Datastar v1.0.4 core and the shadcn-templ behavior bundle. Datastar uses the document nonce under the server’s Content Security Policy. The [Datastar extension reference](docs/extensions.md) explains how to load individual modules when a page needs them. For Datastar responses, use the pinned Go SDK or the helpers under `internal/datastar`. Review the server’s write timeout when adding long-lived SSE endpoints.

The semantic tokens in `assets/css/tokens.css` provide system light and dark themes and reduced-motion values. The Tailwind entry is `assets/css/tailwind.css`, and the compiled stylesheet is committed at `assets/css/ui.css`. Install the standalone Tailwind CSS v4.3.4 CLI as `tailwindcss` on your `PATH` to rebuild it with `make css` after changing utility classes. Use `go tool shadcn-templ` for component tooling. Node.js is unnecessary for the included build and runtime.

## Add UI components

Browse the [shadcn-templ component catalog](https://shadcn-templ.com/docs/components). With the standalone Tailwind CSS CLI installed as described above, run from the project root:

```sh
make component NAME=card
make component NAME="input select table pagination"
```

To install every available UI component at once:

```sh
make component NAME=--all
```

The `--all` flag uses the registry's current UI component index, including components not yet listed in the [LLM-friendly catalog](https://shadcn-templ.com/llms.txt). No hard-coded list needs to be maintained. For individual component names and usage examples, consult the full component catalog.

The target uses the pinned shadcn-templ CLI, installs local component sources and their registry dependencies, regenerates templ output, rebuilds Tailwind CSS, reconciles Go dependencies, and runs tests. Existing component files are not silently overwritten. No Node.js or separate shadcn-templ installation is needed.

For the individual steps:

```sh
go tool shadcn-templ add card
make generate
make css
make tidy
make test
```

Import the resulting packages from your project's module path under `components/`, and use them in your templ views. For application-specific components, create your own `.templ` sources under `components/` and run `make fmt`, `make css`, and `make test`.

The CLI refreshes the component behavior bundle when adding components with JavaScript. After manually editing component scripts, run `go tool shadcn-templ bundle`. The base layout already renders `@components.Scripts()`. Review the changes, run `make test-e2e` for embedded asset or route changes, and use Chromium to verify interactive behavior. Commit the component sources, generated Go files, updated module files, and generated CSS and browser assets as applicable; the production binary embeds the committed assets.

## Development commands

| Command | Purpose |
| --- | --- |
| `make init [MODULE=your-org/your-project]` | Initialize the module path, regenerate, tidy, test, smoke-test, and summarize changes |
| `make dev` | Generate templ and run the local server |
| `make dev-watch` | Regenerate and restart with the optional Air watcher |
| `make test` | Generate templ and run the Go tests |
| `make build` | Generate templ and write `bin/server` |
| `make test-e2e` | Build and HTTP-smoke the production binary |
| `make generate` | Regenerate committed templ output |
| `make sqlc` | Regenerate sqlc database query packages |
| `make fmt` | Format templ and Go sources and regenerate templ output |
| `make tidy` | Reconcile Go module requirements |
| `make css` | Rebuild committed Tailwind utilities |
| `make component NAME="card table"` | Add shadcn-templ components, refresh generated assets and dependencies, and run tests |
| `make component NAME=--all` | Install all UI components available in the registry and run the same refresh and test workflow |

Browser regression tests run with `make test` when Chromium is available. Set `CHROME` to point to a compatible executable. The HTTP smoke test runs independently of Chromium.

## Database and migrations

SQLite is the zero-config default; PostgreSQL 19+ is supported with `DATABASE_DRIVER=postgres` and a `postgres://` or `postgresql://` `DATABASE_URL`. On startup, login/auth tables and migrations are owned and applied first by `github.com/deicod/auth` whenever its service opens (this always happens, independent of `AUTO_MIGRATE`). Embedded forum migrations from `db/migrations/{sqlite,postgres}` then run when `AUTO_MIGRATE=true`; there is no separate `migrate` subcommand, so with `AUTO_MIGRATE=false` apply those forum migrations externally before starting the binary. Idempotent system seeding then creates the built-in groups, default global permissions, default site settings, and initial default ranks once, preserving existing admin-edited values and intentional deletions.

Startup also backfills the post search index once, including on boards that previously applied the search schema and on boards that manage schema migrations externally. The `server create-admin` command follows the same database initialization path using the same environment as the server.

sqlc definitions are in `sqlc.yaml`; run `make sqlc` after editing `db/schema` or `db/queries`.

Store integration tests always run against SQLite. To run the same suite against PostgreSQL, start a disposable database with the included `compose.yaml` service and set `TEST_POSTGRES_URL`:

```sh
docker compose up -d postgres
TEST_POSTGRES_URL='postgres://gobb:gobb@localhost:5432/gobb_test?sslmode=disable' go test ./internal/database ./internal/store/... ./internal/seed ./internal/admin
```

`TEST_POSTGRES_URL=... go test ./...` runs the full suite with the PostgreSQL-backed tests enabled as well.

Continuous integration runs the same matrix in `.github/workflows/ci.yml`: a SQLite job runs `make test` (including Chromium browser tests) and `make test-e2e`, while a PostgreSQL 19 job starts a `postgres:19` service container and runs the full test suite with `TEST_POSTGRES_URL`. The included `compose.yaml` service uses the same PostgreSQL 19 baseline for local runs.

For automatic server restart, run `make dev-watch`. Air is pinned as a module tool, so no separate install is needed. Air rebuilds embedded assets and restarts the server. Refresh the browser after the restart.

## License

Released under the [MIT License](LICENSE).
