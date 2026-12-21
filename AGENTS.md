# Repository Guidelines

## Scope and layout

The `main` branch is the supported Go implementation. Work from the repository root; the CLI and optional Wails/Svelte desktop app share one Go scraper engine. The original Python implementation is preserved on `legacy-python-v1`.

- `runner.go`: shared options, validation, prepared plans, and execution.
- `cli.go`, `main_cli.go`: CLI arguments, events, and process-scoped confirmation.
- `app.go`, `gui.go`, `main_desktop.go`, `main_bindings.go`: desktop lifecycle, Wails window, and binding generation.
- `activity.go`, `attendance.go`, `adb.go`, `media.go`: scraper behavior and device/file operations.
- `frontend/`: plain Svelte UI. Generated bindings and build output are ignored.
- `build.ps1`: independent CLI/app builds and validation.

## Build and validation

Run commands from the repository root in PowerShell:

```powershell
.\build.ps1 -Target cli -Check
.\build.ps1 -Target all -Check
```

CLI validation requires Go. Desktop builds also require Node.js, pnpm, and the Wails CLI version declared in `go.mod`. Runtime scraping requires ADB and ExifTool.

Format changed Go files with `gofmt`. For authored JavaScript/Svelte changes, run `pnpm --dir frontend format`, `pnpm --dir frontend lint`, and `pnpm --dir frontend check`. Prefer pnpm for dependency installation.

Keep disposable build/test files in a fixed ignored directory inside this repository. `build.ps1` owns `.tmp/build`, protects it with an exclusive lock, restores environment overrides, and cleans it in `finally`. Do not use shared scratch roots or remove another run's files.

## Maintenance and data handling

- Keep scraper validation and behavior in the shared Go runner. Interfaces translate inputs and present events.
- Keep CLI builds independent of Wails, frontend assets, and desktop tooling.
- Preserve explicit device selection, bounded retries, resume checks, staged downloads, and verification before device-side cleanup.
- Add focused tests for isolated behavior; mock ADB where possible. Automated checks do not establish live emulator navigation compatibility.
- Do not commit downloaded photos, personal UI XML, generated bindings, or build artifacts.
- Report validation and device assumptions accurately.

## Commit and pull request guidelines

Use unscoped Conventional Commit prefixes such as `feat:`, `fix:`, `refactor:`, `ci:` and `chore:`. Keep subjects imperative and scoped to one change, and do not add a parenthesized scope: use `feat: ...`, not `feat(cli): ...`. Pull request titles follow the same format.

Give each commit a short body that says what changed and why, in prose or full-sentence bullets.

Pull requests open with the problem or context in a few sentences, then list the changes, link the issue when there is one, and give the commands run. Say plainly what was verified and what was not, including whether anything was tried against a live emulator or device, and note known rough edges.

Do not add agent attribution to commit messages or pull request descriptions: no Claude Code session links, `Claude-Session:` trailers, `Co-Authored-By:` agent trailers, or "Generated with Claude Code" lines. The checked-in `.claude/settings.json` turns off Claude Code's own attribution.
