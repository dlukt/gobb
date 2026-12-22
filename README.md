# gobb

gobb is a self-hosted, single-tenant community forum built with server-rendered templ views, progressive Datastar enhancements, reusable shadcn-templ components, sqlc, and SQLite/PostgreSQL storage. Go embeds the views, migrations, and browser assets into one binary.

The M1 foundation includes validated environment configuration, dual-dialect database connections and migrations, idempotent system seeding, an auth adapter (cookie sessions, CSRF, templ mailer, viewer middleware), the `server create-admin` CLI, and a base layout with navigation, flash messages, readiness, and error pages.

## Quick start

Install Go 1.27.5 or newer and Make. The templ, shadcn-templ, Air, and sqlc CLIs are pinned Go tools.

Run the local server with the zero-config SQLite defaults:

```sh
make test
make dev
```

Open [the home page](http://127.0.0.1:8080/) or check `/healthz` for `ok`.

For a new project created from this template:

```sh
make init
make dev
```

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADDR` | `:8080` | Listen address. Use `127.0.0.1:8080` for a loopback-only server. |
| `BASE_URL` | `http://127.0.0.1:8080` | Public origin for canonical links. Use an absolute HTTP(S) origin without path, query, fragment, or userinfo. |
| `DATABASE_DRIVER` | `sqlite` | `sqlite` or `postgres`. |
| `DATABASE_URL` | `file:./data/gobb.db` | Database DSN. SQLite defaults under `DATA_DIR`; PostgreSQL requires a `postgres://` or `postgresql://` URL (PostgreSQL 19+). |
| `DATA_DIR` | `./data` | Runtime data root for SQLite, uploads, avatars, and generated secret material. Created with owner-only permissions and verified writable. |
| `APP_SECRET` | generated in `DATA_DIR` | Secret for signed tokens/CSRF (at least 32 bytes). If unset, a persistent `app_secret` file is created with mode `0600`. |
| `AUTO_MIGRATE` | `true` | Apply embedded database migrations at startup. |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM`, `SMTP_TLS` | unset / `587` / `false` | Outbound email settings. Empty host disables delivery in favor of development mail logging. |
| `MAX_UPLOAD_BYTES` | `10485760` | Per-file upload limit. |
| `TRUSTED_PROXIES` | unset | Comma-separated IPs/CIDRs trusted for client IP headers. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, or `error`. |

Set `ADDR` and `BASE_URL` when changing the local port. For deployment, use the public origin even when a proxy forwards requests to a different listen address.

```sh
make build
ADDR=:8080 BASE_URL=https://example.com ./bin/server
```

## Bootstrap the first administrator

No administrator account is seeded automatically. Create one from the command
line (the command applies pending migrations when `AUTO_MIGRATE` is enabled and
always applies system seeds using the same `ADDR`/`DATABASE_*`/`DATA_DIR`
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
| `cmd/server` | Server entry point and listener |
| `internal/config` | Environment configuration, validation, data directory preparation, and secret persistence |
| `internal/database` | SQLite/PostgreSQL connections and embedded goose migrations |
| `internal/auth` | External auth adapter: cookie sessions, CSRF, templ mailer, and viewer middleware |
| `internal/admin` | Administrator bootstrap logic for the `create-admin` CLI |
| `internal/forum` | Board authorization resolution, write/edit/moderation, community features, media validation, and viewer-filtered read services |
| `internal/storage` | Local-disk attachment/avatar storage behind an interface with atomic writes and path-safe random keys |
| `internal/markdown` | Goldmark GFM rendering, strict HTML sanitization, mention hooks, and plain-text extraction |
| `internal/seed` | Idempotent system groups, permissions, settings, and default definitions |
| `internal/store` | Dialect-independent store interfaces and SQLite/PostgreSQL implementations |
| `internal/testdb` | Isolated SQLite/PostgreSQL test database harness |
| `internal/testboard` | Deterministic seeded board content fixture for tests and development helpers (never used by production seeding) |
| `db` | Embedded migrations plus sqlc schema and query source files |
| `internal/http` | Routes, security headers, and asset serving |
| `internal/views` | templ page, layout, partial, and email template sources |
| `internal/datastar` | Request parsing and HTML/SSE response helpers for Datastar endpoints |
| `components` | Reusable button, dialog, dropdown menu, tooltip, and icon components |
| `assets` | Embedded CSS, browser scripts, and optional Datastar extensions |
| `tests/e2e` | Production binary smoke test |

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

SQLite is the zero-config default; PostgreSQL 19+ is supported with `DATABASE_DRIVER=postgres` and a `postgres://` or `postgresql://` `DATABASE_URL`. On startup, login/auth tables and migrations are owned and applied first by `github.com/deicod/auth`, followed by embedded forum migrations from `db/migrations/{sqlite,postgres}` when `AUTO_MIGRATE=true`. Idempotent system seeding then creates the built-in groups, default global permissions, and default site settings, preserving existing admin-edited values. The `server create-admin` command follows the same migrate/seed path.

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
