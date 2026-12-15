.PHONY: init dev dev-watch build test test-e2e generate sqlc fmt tidy css component

.DEFAULT_GOAL := test

# Initialize a fresh project; MODULE is optional for interactive use.
init: export INIT_MODULE = $(MODULE)
init:
	@if [ -n "$$INIT_MODULE" ]; then ./init.sh "$$INIT_MODULE"; else ./init.sh; fi
	$(MAKE) generate
	$(MAKE) tidy
	$(MAKE) test
	$(MAKE) test-e2e
	git --no-pager diff --stat

generate:
	go tool templ generate

sqlc:
	go tool sqlc generate

fmt:
	go tool templ fmt .
	go tool templ generate
	gofmt -w .

tidy:
	go mod tidy

dev: generate
	go run ./cmd/server

# Optional Air hot-restart workflow; plain `make dev` requires no extra tool.
# Air is pinned as a module tool, and the browser proxy stays off (nonce CSP).
dev-watch:
	go tool air -c .air.toml

build: generate
	mkdir -p bin
	go build -o bin/server ./cmd/server

test: generate
	go test ./...

test-e2e: build
	go test -tags e2e -count=1 ./tests/e2e

# Rebuild Tailwind utilities into the served stylesheet.
# Not part of make test. The committed assets/css/ui.css is what the binary embeds.
# Pin: Tailwind CSS v4.3.4 standalone CLI.
# linux-arm64 sha256 f6d7baae1d350ed3a2defe98d0b5cc58e37400c0173b2e38d42f690ccc4bbfe1
# https://github.com/tailwindlabs/tailwindcss/releases/download/v4.3.4/tailwindcss-linux-arm64
css:
	tailwindcss -i assets/css/tailwind.css -o assets/css/ui.css --minify

# Install one or more local shadcn-templ components and refresh generated assets.
component:
ifeq ($(strip $(NAME)),)
	@echo 'Usage: make component NAME="card table pagination"' >&2; exit 1
else
	@command -v tailwindcss >/dev/null 2>&1 || { echo 'Install the standalone Tailwind CSS v4.3.4 CLI first.' >&2; exit 1; }
	go tool shadcn-templ add $(NAME)
	$(MAKE) generate
	$(MAKE) css
	$(MAKE) tidy
	$(MAKE) test
endif
