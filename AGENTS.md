# Project instructions

- Keep the starter page minimal. Add application routes, data, and interactions when the project requires them.
- Use `cmd/server` for the process entry point, `internal/http` for routing and HTTP behavior, and `internal/views` for server-rendered templ layouts and pages.
- Edit `.templ` sources and regenerate their checked-in Go files with `make generate`. Run `make fmt` before committing source changes.
- Reuse the components under `components` and the semantic values in `assets/css/tokens.css`. Run `make css` with the pinned Tailwind CLI when utility classes change. Keep served assets local.
- Add registry components with `make component NAME="card table"`; see the README for the full workflow. Prefer local components and do not overwrite customized sources without review. For manually edited component JavaScript, run `go tool shadcn-templ bundle` and keep generated browser assets in sync.
- Render normal HTML first. Use the existing Datastar adapter for patch responses and load extensions on pages that use them. Preserve the document nonce and strict Content Security Policy.
- Run `make test` for source changes and `make test-e2e` for startup, route, or embedded asset changes. Use Chromium when checking Datastar or interactive component behavior.
- Follow the README when changing the module path, project title, or environment configuration.
