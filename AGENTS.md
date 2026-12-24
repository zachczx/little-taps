# Repository Guidelines

## Scope and layout

The `main` branch is the supported Go implementation. Work from the repository root; the CLI and optional Wails/Svelte desktop app share one Go scraper engine. The original Python implementation is preserved on `legacy-python-v1`.

- `internal/scraper`: shared options, validation, prepared plans, execution, and scraper behavior with device/file operations (`runner.go`, `activity.go`, `attendance.go`, `messages.go`, `adb.go`, `media.go`).
- `internal/alert`: toast, sound, popup and terminal alerts.
- `internal/cli`, `cmd/little-taps-cli`: CLI arguments, events, process-scoped confirmation, and the CLI entrypoint.
- `internal/desktop`, `main.go`, `bindings.go`: desktop lifecycle, Wails window, and binding generation. Wails builds the root package, so the desktop entrypoint stays at the root.
- `frontend/`: plain Svelte UI. Generated bindings and build output are ignored.
- `justfile`: day-to-day build, run and check recipes. `build.ps1`: isolated CLI/app builds and validation, used by CI.

## Build and validation

Run commands from the repository root:

```powershell
just check       # CLI: gofmt, vet, tests, build
just check-all   # also Svelte checks, desktop-tagged tests and vet, Wails build
```

`.\build.ps1 -Target cli -Check` and `.\build.ps1 -Target all -Check` run the same validation in the isolated scratch directory. The app target tests only the desktop packages. CI runs `-Target cli -Check` in one job; its desktop job builds and checks the same packages with plain Go and pnpm, without the Wails CLI, so check packaging changes with a local build.

CLI validation requires Go. Desktop builds also require Node.js, pnpm, and the Wails CLI version declared in `go.mod`. Runtime scraping requires ADB. ExifTool is optional, used only with permission for photos that are not JPEGs or PNGs.

Format changed Go files with `gofmt` (`just fmt` formats Go and frontend sources). For authored JavaScript/Svelte changes, run `pnpm --dir frontend format` and `just lint`. Prefer pnpm for dependency installation.

Keep disposable build/test files in a fixed ignored directory inside this repository. `build.ps1` owns `.tmp/build`, protects it with an exclusive lock, restores environment overrides, and cleans it in `finally`. Do not use shared scratch roots or remove another run's files.

## Maintenance and data handling

- Keep scraper validation and behavior in the shared Go runner. Interfaces translate inputs and present events.
- Keep CLI builds independent of Wails, frontend assets, and desktop tooling: `internal/desktop` and the root package build only with the `desktop` or `bindings` tag.
- Preserve explicit device selection, bounded retries, resume checks, staged downloads, and verification before device-side cleanup.
- Add focused tests for isolated behavior; mock ADB where possible. Automated checks do not establish live emulator navigation compatibility.
- Do not commit downloaded photos, personal UI XML, generated bindings, or build artifacts.
- Report validation and device assumptions accurately.

## Commit and pull request guidelines

Use unscoped Conventional Commit prefixes such as `feat:`, `fix:`, `refactor:`, `ci:` and `chore:`. Keep subjects imperative and scoped to one change, and do not add a parenthesized scope: use `feat: ...`, not `feat(cli): ...`. Pull request titles follow the same format.

Give each commit a short body that says what changed and why, in prose or full-sentence bullets.

Do not hard-wrap commit bodies or pull request descriptions at 72 columns, terminal width or any other fixed width. Write each paragraph and each bullet as one line and let the viewer wrap it.

Pull requests open with the problem or context in a few sentences, then list the changes, link the issue when there is one, and give the commands run. Say plainly what was verified and what was not, including whether anything was tried against a live emulator or device, and note known rough edges.

Do not add agent attribution to commit messages or pull request descriptions: no Claude Code session links, `Claude-Session:` trailers, `Co-Authored-By:` agent trailers, or "Generated with Claude Code" lines. The checked-in `.claude/settings.json` turns off Claude Code's own attribution.
