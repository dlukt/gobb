# templ + Datastar starter

A blank-slate Go starter with server-rendered templ views, locally served Datastar, and reusable shadcn-templ components. It starts with a single home page and a health endpoint. Go embeds the browser assets into one binary.

## Quick start

Install Go 1.26 or newer and Make. With Go's default toolchain selection, Go fetches the Go 1.27.4 toolchain pinned in `go.mod` when needed. The templ, shadcn-templ, and Air CLIs are pinned Go tools.

For a new project created from this template:

```sh
make init
make dev
```

To try the starter without changing its module path, run `make test` and `make dev` instead.

Open [the home page](http://127.0.0.1:8080/) or check `/healthz` for `ok`.

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADDR` | `:8080` | Listen address. Use `127.0.0.1:8080` for a loopback-only server. |
| `BASE_URL` | `http://127.0.0.1:8080` | Public origin for canonical links. Use an absolute HTTP(S) origin with an optional trailing slash. |

Set both variables when changing the local port. For deployment, use the public origin even when a proxy forwards requests to a different listen address.

```sh
make build
ADDR=:8080 BASE_URL=https://example.com ./bin/server
```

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

Set `homeTitle` in `internal/views/pages/home.templ` to your project name. Update the page content there and the document language in `internal/views/layouts/base.templ` as needed. Set `ADDR` and `BASE_URL` for your environment. Review your changes with `git diff` before committing.

## Project layout

| Path | Purpose |
| --- | --- |
| `cmd/server` | Server entry point and listener |
| `internal/http` | Routes, environment configuration, security headers, and asset serving |
| `internal/views` | templ page and base layout sources |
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
| `make fmt` | Format templ and Go sources and regenerate templ output |
| `make tidy` | Reconcile Go module requirements |
| `make css` | Rebuild committed Tailwind utilities |
| `make component NAME="card table"` | Add shadcn-templ components, refresh generated assets and dependencies, and run tests |
| `make component NAME=--all` | Install all UI components available in the registry and run the same refresh and test workflow |

Browser regression tests run with `make test` when Chromium is available. Set `CHROME` to point to a compatible executable. The HTTP smoke test runs independently of Chromium.

For automatic server restart, run `make dev-watch`. Air is pinned as a module tool, so no separate install is needed. Air rebuilds embedded assets and restarts the server. Refresh the browser after the restart.

## License

Released under the [MIT License](LICENSE).
