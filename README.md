# Small Wonder photo scraper (Go)

A Windows desktop app and CLI for saving attendance and activity photos from the Small Wonder / Taidii Android app. The desktop window uses Wails and plain Svelte; the scraper remains Go. It uses ADB to operate the Android app and ExifTool to write image and file timestamps. It does not need Python.

## Requirements

- Go 1.25 or newer to build
- Node.js 20.19 or newer, pnpm, and Wails CLI v2.15 to build the desktop app
- Microsoft WebView2 Runtime to open the desktop window
- Android platform-tools (`adb`) and ExifTool. ExifTool must be on `PATH`.
- An emulator or device logged into the app

The built executable still needs ADB and ExifTool at runtime. It finds ADB on `PATH`, through `ANDROID_HOME` or `ANDROID_SDK_ROOT`, or in the usual Windows Android SDK location. Use `--adb PATH` for another installation. The default serial and coordinates target the emulated Pixel 8 Pro used by the original scripts. Check connected devices before running and use `--serial` for another device. Attendance also has a `--profile pixel8` coordinate set from the original script. Activity coordinates have only been recorded for the emulator.

## Desktop app

From this directory, build the Windows executable:

```powershell
pnpm --dir frontend install --frozen-lockfile
wails build
.\build\bin\small-wonder-scraper.exe
```

For local development, run `wails dev`. The app finds connected devices through ADB, lets you choose Activity or Attendance, and sends progress, retries, saves, errors, and alerts to the run monitor. Stop cancels the current run. **Test alert** checks the chosen sound, popup, or log-only mode. Activity starts when you press **Start** after opening the first unsaved photo; there is no terminal prompt in the window. You can choose a save folder through the native folder picker. Defaults are under `Pictures\Small Wonder Scraper` in your user folder. The window does not store its settings yet.

The app still needs ADB and ExifTool at runtime. Keep the correct app screen open in the emulator before starting. The desktop app has not been verified against a live emulator yet; the layout and coordinates may need adjustment for your device.

## CLI

From this directory:

```powershell
go build -o small-app-scraper.exe .
& "$env:LOCALAPPDATA\Android\Sdk\platform-tools\adb.exe" devices
```

If ADB is already on `PATH`, `adb devices` works as well.

Open the attendance grid in the app, then run:

```powershell
.\small-app-scraper.exe attendance --serial emulator-5554 --max-pages 30
.\small-app-scraper.exe attendance --until 2025-12-01
```

Attendance saves `YYYY-MM-DD_HHMM_left.jpg` and `YYYY-MM-DD_HHMM_right.jpg` in `downloaded_photos/`. It skips an existing filename, retries a missing download on the same photo, and stops after the configured attempts or an unchanged date. It never moves past `--max-pages`. The `--until` date is inclusive.

Open the **first** activity photo, then run:

```powershell
.\small-app-scraper.exe activity --serial emulator-5554 --max-photos 100 2025-12-19
```

Press Enter at the prompt. Activity saves photos in `downloaded_messages/`, starting at 11:00:00 Singapore time and advancing one second per successfully saved distinct photo. Use `--start HH:MM:SS` to change the starting time. To resume, open the first **unsaved** photo; the CLI counts existing files for that date and continues the sequence. It rejects gaps or conflicting filenames so timestamps do not silently shift. A missing download is retried on the same photo; after all attempts, the run stops without swiping past it. The CLI also stops after two consecutive duplicate downloads or `--max-photos` total saved photos. Set `--download-attempts` to change the default of three taps per photo. Activity duplicate detection compares decoded pixels of consecutive JPEG, PNG or GIF files; other formats need a decoder before activity mode can reliably detect the end.

Both download commands alert when they stop or make no progress for one minute. The default alert prints a message and plays the Windows warning sound. Use `--alert popup`, `--alert terminal`, or `--alert off` to change it. `--stall-after 2m` changes the no-progress interval; `--stall-after 0` disables only that timer. The alert after an exhausted retry still fires unless `--alert off` is set.

Use `.\small-app-scraper.exe alert-test` to check the sound without connecting an emulator. Add `--alert popup` to try the optional desktop popup.

To apply the original manual timestamp repair rule to a file or a directory's immediate files:

```powershell
.\small-app-scraper.exe retime .\downloaded_photos
```

`retime` looks for `YYYY-MM-DD` at the start and `left` or `right` in the filename. It assigns 08:30 or 17:00 Singapore time, respectively. This command overwrites image metadata and filesystem timestamps in place, so use copies when checking it. Filesystem creation time repair requires Windows.

## Operational notes

- The app is controlled through recorded tap and swipe coordinates. If its layout or screen resolution changes, update the coordinate profiles before running.
- ADB waits up to eight seconds for a newly downloaded filename under the device's Pictures directory, then waits for its size to settle. It compares device and local sizes after the pull. Attendance leaves device downloads in place; activity checks the device size again before removing a verified download.
- Activity validates the first image before saving it. Attendance discards its previous UI dump before each new capture, so an old grid cannot be mistaken for the current screen.
- Files are first pulled into a temporary file in the output directory. Metadata must succeed before the file is moved to its final name. Existing final names are not overwritten.
- The output folders and local UI dumps are ignored by this nested Git repository. Do not add personal photos or UI captures to Git.
- Run `go test ./...` for the CLI and scraper core. After a desktop build, run `go test -tags desktop ./...` for the Wails bridge too. A real device run is still needed to verify navigation and download timing.
