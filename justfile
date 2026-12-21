# Small Wonder Scraper tasks. Run `just` to list them.
# The CLI recipes need only Go; desktop recipes also need pnpm and the Wails CLI.

set windows-shell := ["pwsh", "-NoLogo", "-NoProfile", "-Command"]
set shell := ["bash", "-cu"]

cli_out := "build/bin/small-app-scraper" + if os_family() == "windows" { ".exe" } else { "" }

# List recipes.
[private]
default:
    @just --list --unsorted

# Run the CLI from source, e.g. `just run doctor --serial emulator-5554`.
[group('dev')]
run *args:
    go run ./cmd/small-app-scraper {{ args }}

# Start the desktop app with live frontend reload.
[group('dev')]
dev:
    wails dev

# Build the CLI into build/bin.
[group('build')]
build-cli:
    go build -o {{ cli_out }} ./cmd/small-app-scraper

# Build the desktop app into build/bin.
[group('build')]
build-app:
    wails build

# Build the CLI and the desktop app.
[group('build')]
build: build-cli build-app

# Regenerate the frontend's Wails bindings.
[group('build')]
bindings:
    wails generate module

# Run Go tests for the CLI build.
[group('check')]
test *args:
    go test {{ args }} ./...

# Run Go tests including the desktop package.
[group('check')]
test-desktop *args: frontend
    go test -tags desktop {{ args }} ./...

# Vet the CLI and desktop builds.
[group('check')]
vet:
    go vet ./...
    go vet -tags desktop ./...

# Format Go and frontend sources.
[group('check')]
fmt:
    gofmt -w .
    pnpm --dir frontend format

# Lint and type-check the frontend.
[group('check')]
lint:
    pnpm --dir frontend lint
    pnpm --dir frontend check

# Fail if Go files need gofmt.
[group('check')]
fmt-check:
    {{ if os_family() == "windows" { "$files = gofmt -l .; if ($files) { $files; exit 1 }" } else { "files=$(gofmt -l .); if [ -n \"$files\" ]; then echo \"$files\"; exit 1; fi" } }}

# Everything CI checks for the CLI: formatting, vet, tests and a build.
[group('check')]
check: fmt-check build-cli
    go vet ./...
    go test ./...

# Everything CI checks, including the desktop app.
[group('check')]
check-all: check lint test-desktop build-app
    go vet -tags desktop ./...

# Install frontend dependencies.
[group('setup')]
install:
    pnpm --dir frontend install --frozen-lockfile

# Build the frontend into frontend/dist, which the desktop binary embeds.
[group('setup')]
frontend: install
    pnpm --dir frontend build

# Remove build output.
[group('setup')]
clean:
    {{ if os_family() == "windows" { "Remove-Item -Recurse -Force -ErrorAction SilentlyContinue build/bin, frontend/dist" } else { "rm -rf build/bin frontend/dist" } }}
