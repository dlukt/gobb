# Develop gobb

Install Go 1.27.5 or newer and Make, then start the development server from the repository root.

```sh
make dev
```

Open [gobb on port 8080](http://127.0.0.1:8080/). The development and production commands accept the same [environment settings](OPERATIONS.md#configuration).

## Customize a fork

If you want your fork to use a different Go module path, run `make init` from the root of a fresh checkout with Make, Bash, Git, and Go installed.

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

Set the board name, tagline, and other site settings under **Administration → Settings**. The initial values come from the seed package and are listed in the [forum specification](SPEC.md#13-defaults).

For changes to the home page or document language, edit the [board index](../internal/views/pages/home.templ) or the [base layout](../internal/views/layouts/base.templ). Set `ADDR` and `BASE_URL` for your environment. Review your changes with `git diff` before committing.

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

The base layout loads the local Datastar v1.0.4 core and the shadcn-templ behavior bundle. Datastar uses the document nonce under the server’s Content Security Policy. The [Datastar extension reference](extensions.md) explains how to load individual modules when a page needs them. For Datastar responses, use the pinned Go SDK or the helpers under `internal/datastar`. Review the server’s write timeout when adding long-lived SSE endpoints.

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
