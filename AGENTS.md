# Repository Guidelines

These guidelines cover the `legacy-python-v1` branch. The supported Go version lives on `main` and is maintained in the independent `go-scraper/` Git checkout. Keep that checkout separately tracked.

## Project Structure & Module Organization

This repository downloads photos from the Small Wonder (Taidii) Android app through ADB. Source files live at the repository root:

- `attendance_scraper.py`: reads attendance dates and times from UI XML, downloads photos, and writes metadata.
- `activity_feed.py`: downloads an opened photo sequence, detects duplicates with Pillow, and assigns timestamps starting at 11:00 on the supplied date.
- `clean_time.go`: Windows-only utility that rewrites file and EXIF timestamps using Singapore time.
- `ui.xml`, `ui_dump.xml`, `ui_list.xml`: captured Android UI hierarchies; attendance scraping overwrites `ui_dump.xml`.
- `requirements.txt`: pinned Python dependencies. Downloads go to `downloaded_photos/` or `downloaded_messages/`; there are no dedicated source, test, or asset directories.

## Build, Test, and Development Commands

Use Python 3.14, Android platform-tools (`adb`), and ExifTool. Go is needed only for the timestamp utility. Run commands from the repository root:

```powershell
python -m venv .venv
.venv\Scripts\Activate.ps1
python -m pip install -r requirements.txt
adb devices
python attendance_scraper.py
python activity_feed.py 2025-12-19
```

Open the attendance grid before running attendance scraping. For activity downloads, open the first photo before confirming the prompt. Verify `ADB_ID`, coordinates, and delays against your device; defaults target an emulated Pixel 8 Pro. Keep only the intended device connected because photo pulls omit the device selector.

`go run clean_time.go <file_or_directory>` rewrites timestamps in place. Use copies with filenames beginning `YYYY-MM-DD` and containing `left` or `right`.

## Coding Style & Naming Conventions

Use four-space Python indentation, `snake_case` functions and variables, and `UPPER_SNAKE_CASE` configuration constants. Keep device settings near the top of each script. Format Go changes with `gofmt -w clean_time.go`. No Python formatter, linter, or build pipeline is configured.

## Testing Guidelines

No automated tests or coverage threshold currently exist. For new isolated logic, add `unittest` tests under `tests/test_*.py` and run `python -m unittest discover -s tests`. Mock ADB and ExifTool calls. Manually verify navigation, duplicate detection, filenames, and metadata on disposable photos.

## Commit & Pull Request Guidelines

Use short, imperative subjects. PRs should describe behavior changes, validation performed, device assumptions, and relevant issues. Include sanitized screenshots only when explaining UI navigation changes.

## Data Handling

Do not commit downloaded photos or personal UI data; download directories are not currently ignored. Review XML diffs before staging. Activity scraping deletes device-side downloads after successful pulls, and metadata tools overwrite originals, so validate changes with disposable data.
