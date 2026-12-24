# Little Taps

Little Taps is a Windows desktop app and CLI for saving attendance and activity photos, and the chat with the school, from the Small Wonder / Taidii Android app. The desktop window uses Wails and plain Svelte; the scraper remains Go. It uses ADB to operate the Android app and writes JPEG and PNG capture dates and file timestamps itself. It does not need Python or ExifTool.

The `main` branch contains the Go CLI and desktop app. The original Python implementation is archived on `legacy-python-v1`.

Run the commands below from the repository root, the directory containing `go.mod` and `justfile`. Tasks use [just](https://github.com/casey/just); run `just` to list them.

## Supported interfaces

Both interfaces use the same Go runner for validation, tool checks, downloads, retries, timestamps, cleanup and progress events.

| Interface | Executable | Role | Build dependencies |
| --- | --- | --- | --- |
| CLI | `build/bin/little-taps-cli.exe` | Full commands, scripting and troubleshooting | Go |
| Desktop app | `build/bin/little-taps.exe` | Activity/Attendance/Messages runs, Start/Stop and a live monitor | Go, Node.js, pnpm and Wails |

The CLI is independently supported: building, testing and running it does not require the frontend or WebView2. The app is an optional interface over the runner. Advanced commands such as `retime` can remain CLI-only. The executables have separate entrypoints, `cmd/little-taps-cli` for the CLI and the root `main` package for the desktop app: the CLI accepts commands; the desktop app accepts no arguments or `gui`. Console commands passed to the desktop executable are rejected with a visible error dialog.

From this directory, build either interface or both:

```powershell
just cli
just app
just build
```

Check before pushing with `just check` (CLI: gofmt, vet, tests and a build) or `just check-all` (adds Svelte checks, desktop-tagged tests and vet, and the Wails build). Other recipes: `just run ARGS` runs the CLI from source, `just dev` starts `wails dev`, `just fmt` formats Go and frontend sources, and `just test` and `just test-desktop` pass extra flags through to `go test`.

`build.ps1` remains for CI and isolated builds: `.\build.ps1 -Target cli|app|all [-Check]` runs the same steps. With `-Check`, `app` tests only the desktop packages and leaves the scraper and CLI tests to `cli`. It keeps disposable build/test files under the ignored `.tmp/build` directory and cleans it on completion. An exclusive `.tmp/build.lock` lease protects scratch files through cleanup; a concurrent invocation stops with retry guidance before touching them. The ignored lock file remains after the lease is released. Managed Go and pnpm caches remain separate.

## Requirements

- Go 1.26 or newer to build
- Node.js 20.19 or newer, pnpm, and Wails CLI v2.17 to build the desktop app
- Microsoft WebView2 Runtime to open the desktop window
- Android platform-tools (`adb`)
- Optional: ExifTool on `PATH`, only to write capture dates into GIFs and other photos that are not JPEG or PNG
- Optional: `jpegtran` from [libjpeg-turbo](https://libjpeg-turbo.org/) (`winget install libjpeg-turbo.libjpeg-turbo.VC`), to save original photos upright without re-encoding them. It is found on `PATH` or in the installer's `C:\libjpeg-turbo64\bin`
- An emulator or device logged into the app

The built executable still needs ADB at runtime. It finds ADB on `PATH`, through `ANDROID_HOME` or `ANDROID_SDK_ROOT`, or in the usual Windows Android SDK location. Use `--adb PATH` for another installation. The default serial and coordinates target the emulated Pixel 8 Pro (1344x2992) used by the original scripts. Check connected devices before running and use `--serial` for another device. Attendance also has a `--profile pixel8pro` coordinate set for a physical Pixel 8 Pro (`--profile pixel8` is kept as an alias). Activity coordinates have only been recorded for the emulator.

For desktop builds, install the Wails CLI version used by `go.mod` once:

```powershell
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.4
wails version
```

Ensure Go's bin directory, usually `%USERPROFILE%\go\bin`, is on `PATH`. The app build installs frontend dependencies through `pnpm install --frozen-lockfile`.

New to this? [Set up an emulator](docs/emulator-setup.md) goes from a PC with nothing installed to a Pixel 8 Pro emulator that Little Taps can use.

Before running either interface, start the emulator and sign into the Android app. With ADB on `PATH`, check the device:

```powershell
adb devices
```

The intended device must have state `device`; resolve `offline` or `unauthorized` before starting. If ADB is not on `PATH`, use its full executable path as shown in the CLI example below.

## Desktop app

From this directory, build the Windows executable:

```powershell
just app
.\build\bin\little-taps.exe
```

In the desktop window, **Run options** (`Ctrl+B`) holds the device, the dates and the save folder. It is closed at first, opens by itself when it needs something, such as a save folder or an activity's date, and otherwise stays as you left it.

1. Choose **Activity**, **Attendance** or **Messages** in the command bar.
2. Pick the device from the list of connected devices, which also refreshes when the window regains focus. The top of the main pane says what to do if no device is ready, for example allowing USB debugging. To type a serial instead, choose **Enter a serial manually…**. If ADB was not found, enter its path as the **ADB executable** in Settings and press **Refresh devices**. When no device is connected or ADB is missing, **How to set up an emulator** opens the [setup guide](docs/emulator-setup.md) in your browser.
3. Choose a save folder. Activity needs a photo date and starting time; Attendance needs a screen profile, and **Go back to** optionally sets the oldest day to read. Messages needs the first day to save, and is given one from what the folder holds: the first day a run stopped part-way through, else the last day saved. **Last day** is optional; without it the run reads to the newest message. Keep activities and messages in folders of their own, since their photos are named alike.
4. In the Android app, open the first **unsaved** activity photo, the attendance grid, or the chat with the school under **Message**.
5. For attendance, press **Save missing days** at the top of the main pane. It runs from today back to the earliest day that is still to save, and says which day that is; when nothing older is left it is **Save today**. For activity or messages, or for an attendance run with your own dates, press **Start run** under the options, which reads **Run with options** while the headline's button leads. A run can start once the selected device is ready, and `Ctrl+Enter` presses whichever button is the strong green one. Follow the time left, retries, saves, errors, and alerts in the **Log** tab. When the run ends, its new photos are in a strip above the calendar. Use **Stop run** to cancel.

Beside the run options are two panes, side by side on a wide screen and one above the other on a narrower one. **Log** follows the current run, and shows the last one when nothing is running. Its log has a line for each day, which opens to that day's steps; days with a retry, a warning or an error open by themselves. **Verbose log** in the menu beside it shows every line with each file's path, and **Copy log** copies them all. A past run's log is read from the last 512 KB of its file, and says so when it is longer; **Open log** opens the whole file. The main pane reads the save folder's filenames and shows what is left to save, over a month calendar of what the folder already holds. For attendance, the top half of each day is its sign-in and the bottom half its sign-out: green with the time when saved, amber and **To save** when it is not, and hatched when a note says the app has no photo. For activity, each day has its number of photos, in a stronger green the more there are. For messages, each day has its number of photos, videos and documents, or **Text** when only messages were saved, and **Partial** when a run stopped part-way through it; the **Day** tab has the day's messages, photos and documents, and opens a document in its own app. The two buttons at the end of the month's line switch between that calendar and **Details**, a list of every saved day with its first and last times and its number of photos or files. **Show photos in the calendar**, under **General** in Settings, shows the saved photos there behind the marks. While it is on, the app keeps small copies of them in `%LOCALAPPDATA%\Little Taps\thumbs` so they load quickly. It deletes the copies when you turn it off, and at its next start it deletes those of photos that are gone or have changed. **Show post counts in the calendar**, also under **General**, adds the number of posts saved to each activity day and to the totals. The calendar reloads after each saved photo or note and when a run ends, It reads month folders `01` to `12` one level down too, and lists any file whose date does not match its month folder, or its year when the save folder is named for one, such as `2026`.

**Settings** (`Ctrl+,`) has five sections. **Alerts & pace** holds the Pace slider, the alert method with a **Test** button that checks it without starting a scrape, and a switch with a minutes field for the stall alert. Weekends, holidays and the screen profile are under **Attendance**, month folders and the photo to save under **Files**, and maximum items, download attempts and the ADB path under **Advanced**. Runs start from the window without a terminal prompt. Default save folders are under `Pictures\Little Taps` in your user folder. Settings (device, folders, profile, ADB path, limits, alert mode, theme and log view) are saved between sessions under your user config folder (`%APPDATA%\Little Taps\settings.json`), alongside full per-run logs (`logs\`) and failure diagnostics (`diagnostics\`). Use **Open folder**, **Open log**, and **Open diagnostics** in the same menu to inspect outputs directly in Explorer. The **History** tab lists the last ten runs, and choosing one shows its result and its whole log. If **Check screen** finds another app on the device, **Open Small Wonder** starts it and checks again. **Copy the CLI command** is in the command palette (`Ctrl+K`).

For local development after installing the desktop build dependencies, run `just dev`. It keeps its settings in `settings-dev.json`, starting from a copy of yours, so trying things out does not change the app's own settings.

The app still needs ADB at runtime. It runs ADB without console windows, so they do not take focus. Keep the correct app screen open in the emulator before starting. The desktop app is in regular use against the emulated Pixel 8 Pro. On another device, the coordinates may need adjusting.

## CLI

From this directory:

```powershell
just cli
.\build\bin\little-taps-cli.exe help
.\build\bin\little-taps-cli.exe doctor --serial emulator-5554
& "$env:LOCALAPPDATA\Android\Sdk\platform-tools\adb.exe" devices
```

`help` lists the commands and their flags, and `COMMAND --help` says what each flag does. A run marks each saved photo with ✓, each retry, warning and alert with !, and each error with ✗, in colour on a terminal. Set `NO_COLOR` to turn the colour off.

`stocktake [--mode attendance|activity|messages] FOLDER` lists what a save folder holds, read from the filenames: each attendance date's sign-in and sign-out (photo or no-photo note, with the time), each activity date's photo count and posts, or each date's photos, documents and text file from the chat, with totals and the number of other files. It reads month folders `01` to `12` inside FOLDER too and lists misplaced files. `organize FOLDER` moves the photos and notes the scraper named into FOLDER's month folders: those saved straight into FOLDER and those in the wrong month folder. It leaves a file whose month folder already has one of that name, and, in a year folder, files from another year. It does nothing while a run is using the folder.

`doctor` runs the same preflight checks used before a scrape: ADB discovery, whether the optional ExifTool and jpegtran are installed, device readiness, screen resolution against the selected profile, foreground app (`com.taidii.diibear.busybees`), grid visibility for attendance mode, and for messages mode whether the chat is open.

If ADB is already on `PATH`, `adb devices` works as well.

Open the attendance grid in the app, then run:

```powershell
.\build\bin\little-taps-cli.exe attendance --serial emulator-5554 --max-pages 30
.\build\bin\little-taps-cli.exe attendance --until 2025-12-01
```

Attendance saves `YYYY-MM-DD_HHMM_sign-in.jpg` and `YYYY-MM-DD_HHMM_sign-out.jpg` in `downloaded_photos/`. It skips a photo already saved under that name or the earlier `_left`/`_right` name, and retries a missing download on the same photo. When the app shows a sign-in or sign-out time but no photo downloads, which happens when no photo was uploaded, the run asks whether the photo is missing in the app. It alerts first, then waits: in the desktop window a question in the main pane offers **Photo is missing**, **Try again** and **Photo is there, stop and report**, and an interactive CLI asks `[m]/[r]/[s]`. It asks after the first failed download instead of retrying blind. **Photo is missing** writes `YYYY-MM-DD_HHMM_sign-in.no-photo.txt` (or `_sign-out`) with that time and carries on once it is back on the grid; **Photo is there, stop and report** ends the run with diagnostics. A CLI run without a terminal does not ask: it notes the photo after the configured attempts. Later runs skip a photo with a note; delete the note to try it again. It stops on other download errors, if it cannot return to the grid, or on an unchanged date.

Attendance skips weekends by default: from a Monday it taps Previous three times and reads Friday, without opening Saturday and Sunday. The date read afterwards is processed whatever it is, so a tap the app missed loses no day. Use `--skip-weekends=false`, or turn off **Skip weekends** in the desktop app, when there was weekend attendance. It skips Singapore public holidays the same way, including the Monday given when a holiday falls on a Sunday, tapping Previous once for each skipped day; use `--skip-holidays=false`, or turn off **Skip public holidays**, to open them. The holiday list covers 2025 to 2027, from the Ministry of Manpower's announcements, in `internal/scraper/holidays.go`; a run reaching a year without a list warns once and opens that year's holidays like other days. Add each year when MOM publishes it, usually in June.

`--continue`, or **Start from the oldest saved day** in the desktop app, carries on a backlog instead of starting from the app's date. The run finds the earliest attendance date with a photo or no-photo note in the save folder, including its month folders, and taps Previous back to it, reading the screen only after every 15 taps rather than at every date. It reads that date again, which skips what is saved and fills in a missing side, then carries on backwards. Dates newer than the earliest saved one are not read, so a gap between saved dates is not filled; the calendar shows gaps, and **Save missing days** fills them. If the app took a tap twice and the run lands before the earliest saved date, the log warns which dates were not read. It never moves past `--max-pages`. The `--until` date is inclusive. A run reads backwards from the date open in the app, so one that starts before `--until`, or outside a year folder, stops with an error and saves nothing: go to the newest day in the app first.

With `--month-folders`, or **Save into month folders** in the desktop app, each photo and note is saved in a subfolder of the save folder named for its month, `01` to `12`, so the save folder is usually a year such as `Photos\2026`. Photos saved straight into the save folder earlier are still found and skipped. When the save folder is named for a year, an attendance run stops cleanly at the first date from another year, and an activity run for another year's date is refused before it starts. An activity date's photos must all be in its month folder; the run stops and asks you to move any left in the save folder. It is off by default. With it on, the desktop app's main pane offers **Move into month folders**, which does what `organize` does. `retime` on a folder, and the cleanup of a run that was killed, cover its month folders too.

Open the **first** activity photo, then run:

```powershell
.\build\bin\little-taps-cli.exe activity --serial emulator-5554 --max-photos 100 2025-12-19
```

Press Enter at the prompt. Activity saves photos in `downloaded_messages/`, starting at 11:00:00 Singapore time and advancing one second per saved photo. Use `--start HH:MM:SS` to change the starting time. To resume, open the first **unsaved** photo; the CLI counts existing files for that date and continues the sequence. It rejects gaps or conflicting filenames so timestamps do not silently shift. A missing download is retried on the same photo; after all attempts, the run stops without swiping past it. The run saves every photo of the post, including one identical to the photo before it, and the log says when that happens. It stops at the post's last photo or at `--max-photos` total saved photos. If Android does not report which photo is open, it cannot tell a repeated photo from a swipe that did not move: it then leaves out a photo identical to the one before, warns that it did, and stops after two in a row. Set `--download-attempts` to change the default of three taps per photo. Photos are compared by the decoded pixels of consecutive JPEG, PNG or GIF files; activity mode needs a decoder for any other format.

`activity --feed YYYY-MM` (beta), or **Walk the feed** in the desktop app, starts from the open Activities feed instead and saves every post of a month, newest first. If the feed already shows a day of that month, the run starts from the newest date on screen and does not scroll up; the last message then says that newer posts of the month were not read. To read the whole month, scroll the feed above it first. If the feed shows another month, the run finds the newest post of the chosen month itself.

The app does not always list posts strictly newest first: it can load a batch of posts twice, and can list a post among older ones. A run skips posts it has already read and carries on, and reads up to two weeks past the chosen months, without opening those older posts, to find any listed late. It then scrolls the feed back up to the last post of the chosen months, so a run of the month before can start from there. It stops with an error only if the feed keeps repeating without listing anything older.

To save several months in one run, add `--until YYYY-MM`, or fill in **Back to month**: `activity --feed --until 2026-09 2026-12` goes from December back to the end of September. `--max-photos` covers the whole run, so raise it for several months. With month folders on and a save folder named for a year, all the months must be in that year.

To resume part-way, add `--from YYYY-MM-DD`, or fill in **Resume from date**: the run finds that day wherever the feed is, saves it and older days, skips photos already saved, and does not read newer days. Scrolling the feed to that day first saves time.

`activity --feed --check YYYY-MM`, or **Nothing, only check saved photos** in **What to save** under **Walk the feed**, finds missing photos without saving any. It goes through the month's posts without opening them, reads how many photos each has (the app's **Total N** label, or the thumbnails when there are nine or fewer), and compares each day's total with the photos in the save folder and its month folders. It works for photos saved either way, and `--from` and `--until` work the same way. The report lists days with fewer photos saved than the app has, days with more, and any days it did not reach because the feed ended first. It compares only counts, so a photo saved twice can hide one that is missing. To save the missing photos of a day a feed run saved, run the feed again from that day. For photos saved from an open photo, a feed run does not recognise the earlier filenames and saves the day again.

```powershell
.\build\bin\little-taps-cli.exe activity --feed --check --output Photos\2026 2026-11
```

Videos are saved too, as the server's file, usually an `.mp4`. A video counts as one of the post's photos: it takes its place in the filenames, and counts towards `--max-photos` and in `--check`. The feed marks a post whose first item is a video, and the run also recognises the app's player and a video among a post's photos when it opens one. It waits for as long as the download keeps growing and checks that the file is whole before removing it from the device. A video that cannot be saved does not stop the run. The log warns, the last message names it, and a note such as `2026-06-08_180800_000.not-saved.txt` takes its place in the save folder and says why; a later run tries that video again and removes the note once it is saved. The app itself opens only the first item of a post that starts with a video, so anything after it is noted the same way and has to be saved by other means. A video keeps the recording time stored in it, and only its file times are set from the post. A run from an open photo saves videos as well, but writes no note for one it passes over.

A feed run also saves each post itself, as a screenshot of how the feed shows it, since the teacher's text is not in the photos. `2026-12-18_144600_post.jpg` goes in the same folder as the post's photos and is dated like the first of them; a second post at the same minute ends in `_post-2`. A post with only text gets one too. Pictures are not counted as photos, in `--max-photos` or in `--check`. To add them to a month a feed run saved earlier, run the feed over it again: photos already saved are not downloaded again. A post taller than the screen is pictured from its top, as far as fits. A picture that cannot be saved is a warning and does not stop the run. A run from an open photo does not see the post, so it saves none.

`activity --feed --posts-only YYYY-MM`, or **Posts only** in **What to save**, saves these screenshots of the posts and nothing else. It opens no post, so it is much quicker, and it leaves the photos in the save folder exactly as they are. Use it for months whose photos you already have, however they were saved. `--from` and `--until` work the same way, `--max-photos` does not apply, and posts already saved are skipped.

The app's photos carry no date of their own, so a feed run dates each one from its post, one second apart. Photos posted after 17:00 are dated from 17:00:00 on instead, so an evening post does not make a school-day photo look like an evening one. If a day has several posts after 17:00, their photos follow one another in the order posted. Filenames keep the time of the post.

### Messages

Open the chat with the school, under **Message** in the app, then run it with the first day to save:

```powershell
.\build\bin\little-taps-cli.exe messages --output Photos\Chat 2026-12-01
.\build\bin\little-taps-cli.exe messages --until 2026-11-30 --output Photos\Chat 2026-11-01
```

The run pulls older messages in until the chat goes back past that day, then reads forward to the newest message, or to the end of the `--until` date. In the desktop app these are **First day** and **Last day** in **Messages**. Files go to `downloaded_chat/` unless `--output` says otherwise, and `--month-folders` works as in the other modes.

- From the staff, whom the app marks **Teacher**, it saves photos and videos, documents, and announcements. From everyone it saves the text.
- Photos and videos are the files the server sent, named and dated like activity ones: `2026-12-16_101200_000.jpg`. Those sent after 17:00 are dated from 17:00:00 on.
- A document keeps its own name after the time: `2026-12-21_165901_001_Medicine Form.pdf`. The PDFs attached to an announcement, and the PDF behind a newsletter's pictures, are saved the same way. An announcement with text of its own is also saved as pictures of its page, `..._page-01.jpg` and on. So is a newsletter that you opened in the app before, since the app then does not download its PDF again.
- `2026-12-16_messages.txt` has all of a day's text: who wrote, what they replied to, the text of announcements, and the names of the files saved. If the run stops part-way through a day, what it read is in `2026-12-16_messages-partial.txt` instead, and the next run that gets through the day replaces that with the whole file.
- Each day is also saved as pictures of the chat as the app shows it, `2026-12-16_101200_messages-01.jpg` and on, so the messages can go into a photo library such as Google Photos. A page is about a phone screen, is cut between messages where it can be, and is dated from its first message. A day gets its pictures once it was read to its end, and they stay as they are while its messages do, so a library does not get them twice. A day saved before without pictures gets them when a run reads it again. `--pictures=false`, or **Save messages as pictures too** under **Settings > Files**, turns this off. They do not count towards `--max-files`.
- The times inside the pictures are the ones the app shows, in the device's time zone. An emulator set to GMT shows them 8 hours behind Singapore; set its time zone to Singapore before the run to have them right. The names and dates of the files are in Singapore time either way.
- Times are in Singapore time, whatever the device is set to. The app shows one time for messages sent close together, so they share it, in order.
- `--max-files` (default 500) limits the files of one run. A later run with the same dates skips what is saved, without opening it again.
- Use a folder of its own for the chat, not the one for activity photos: the two name photos the same way, so a chat photo could be taken for an activity photo saved already.
- With month folders in a folder named for a year, a run without `--until` stops at the end of that year.
- If the app does not load messages that an earlier run saved, the run stops and says so. If the chat ends before the first day and there is nothing to compare with, the run goes on, and says from when it has messages. The app gives the oldest message it has loaded a time of its own, so if it turns out that older ones were only not loaded, a photo of that first group can be saved again under another time by a later run.
- A file that cannot be saved gets a note, `....not-saved.txt`, with the reason, and the next run tries it again. Three new ones in a row stop the run, since the app has then most likely lost its connection.

The run opens the staff's announcements in the date range, since that is the only way to reach their text and files. It never presses their **Read** button, and never touches the message box or the attach buttons. The app sometimes closes by itself when a notification arrives while it is open; the run then stops and says so, and can be started again from the chat.

### Scripting and shared options

For scripting, add `--yes` before the date to skip the Enter prompt. You must still open the first unsaved photo beforehand. Ctrl+C cancels a scrape, including while the CLI is waiting for confirmation, and exits the command process. The confirmation reader belongs to that process: a blocked stdin read ends on input, EOF or process exit. It is not a reusable cancellation API for a long-lived host. Flags go before the positional activity date.

For example, after preparing the Android app screen:

```powershell
.\build\bin\little-taps-cli.exe activity --serial emulator-5554 --yes --alert terminal --max-photos 100 2025-12-19
.\build\bin\little-taps-cli.exe activity --help
```

The download commands alert when they stop or make no progress for one minute. The default alert (`toast`) shows a persistent Windows toast notification (falling back to the Windows warning sound if toast delivery fails). When `little-taps.exe` is this program or sits beside the CLI, clicking the toast or its **Open Little Taps** button opens the desktop app, or brings its window forward. For that, the first toast registers a `little-taps:` link for your Windows user, and it keeps the toast's icon in `%LOCALAPPDATA%\Little Taps`. `--alert-photo`, or **Show a new photo in the finished toast** in Settings, puts the first photo the run saved in the toast that says it finished. It is off by default, since anyone who can see the screen or its notifications then sees the photo; a photo Windows cannot show is left out. Use `--alert sound`, `--alert popup`, `--alert terminal`, or `--alert off` to change it. `--stall-after 2m` changes the no-progress interval; `--stall-after 0` disables only that timer. Stop and failure alerts still fire even after an earlier stall alert, unless `--alert off` is set.

`--pace` (0.5 to 3, default 1) scales how long the scraper waits for the app to settle after a tap or swipe, and how long it waits for a downloaded photo to appear. Raise it, for example to `--pace 1.5`, if a slow emulator misses photos or loses its place; lower it to run faster on a quick device. The swipe gesture itself keeps its fixed length so it is not read as a fling or long press. The desktop app has the same setting as Pace.

`--photo-source` picks which copy of each photo is saved. `original`, the default, saves the file the server sent. `recompressed` saves the copy the app re-encodes into Pictures, as versions before the original copy was used did. The two look the same: the server already sends small photos, at 640×480 or 1280×720, and the app re-encodes them at quality 90 without resizing. The original avoids that second round of compression. It is stored sideways with an EXIF rotation tag, so with `jpegtran` installed the scraper turns its pixels upright losslessly and resets the tag. Without `jpegtran` the tag is kept, which most viewers follow, and the run warns once. The desktop app has the same setting as Photo to save, under Advanced settings.

Both interfaces accept item limits from 1 to 10,000, download attempts from 1 to 10, and stall intervals from 0 to 24 hours. The app enters stall intervals in whole minutes; the CLI accepts Go durations such as `30s` or `2m`. The CLI now applies the same upper limits as the app.

Use `.\build\bin\little-taps-cli.exe alert-test` to check the Windows toast without connecting an emulator. Add `--alert sound` or `--alert popup` to test other alert modes.

To set capture dates and file times again from the filenames of a file or a directory's immediate files:

```powershell
.\build\bin\little-taps-cli.exe retime .\downloaded_photos
```

`retime` reads the Singapore time from activity names (`YYYY-MM-DD_HHMMSS_NNN`, or `_post` for the picture of a post), pictures of announcements from the chat (`YYYY-MM-DD_HHMMSS_NNN_page-01`), and attendance names (`YYYY-MM-DD_HHMM_sign-in`, `_sign-out`, or the earlier `_left` and `_right`). Older names with only a date and `left` or `right` get 08:30 or 17:00. Activity photos named after 17:00 are dated from 17:00:00 on, as a feed run does; this includes classic activity photos saved with a `--start` after 17:00. JPEGs and PNGs are written directly, and videos get only file times; GIF and other formats need ExifTool on `PATH` and are skipped without it. PDFs and other documents are skipped. This command overwrites image metadata and filesystem timestamps in place, so use copies when checking it. Only Windows can set the file creation time.

## Operational notes

- Before the first tap, every mode runs preflight checks on the screen resolution (`wm size`) and foreground package (`com.taidii.diibear.busybees`). Attendance uses UI node bounds for the grid's photo thumbnails and previous-date arrow when available, falling back to profile coordinates, and automatically taps **Wait** if Android shows an "isn't responding" (ANR) dialog.
- Every run writes a full log under `%APPDATA%\Little Taps\logs\`. If a run stops on an error (rather than user cancellation), a diagnostics folder (`run.log`, `ui.xml`, and `screen.png`) is saved under `%APPDATA%\Little Taps\diagnostics\`, outside the repository.
- ADB waits up to eight seconds for a newly downloaded filename under the device's Pictures directory, then waits for its size to settle. The Pictures file is a copy the app re-encodes. With the `original` photo source, the scraper pulls the file the app keeps under `Android/data/com.taidii.diibear.busybees/files/busybees/download` instead, the photo as the server sent it. If that file is missing, it saves the Pictures copy and warns once. The saved extension follows the file's contents: the app's copy ends in `.png` but holds a JPEG. It compares device and local sizes after the pull. Attendance leaves device downloads in place; activity checks the device sizes again before removing both copies of a verified download.
- The app saves a video to the same folder of its own, growing as it downloads, and then copies it to the device's Movies directory. The scraper takes the download as finished when that copy is there, or once the file has not grown for 20 seconds, and checks that it holds both its media and its index before saving it.
- The app downloads an announcement's attachment to `files/busybees/file` under its own name, a file sent in the chat to a folder inside that one, and a newsletter's PDF to `files/busybees/pdf` under a number. The scraper takes only a new file in the place for its kind, waits until it stops growing and, for a PDF, has its last line, checks PDFs and Office files again after the pull, and removes the device copy only if this run downloaded it. An attachment that is there already is copied and left. After a download that did not arrive in time, the run waits until nothing has arrived for two minutes before it tries another of the same kind, since the late file could be taken for it.
- Activity validates the first image before saving it. Attendance discards its previous UI dump before each new capture, so an old grid cannot be mistaken for the current screen.
- Files are first pulled into a temporary file in the output directory. Their capture dates (EXIF `DateTimeOriginal` and `CreateDate`) and file times must be written before the file is moved to its final name. Existing EXIF data is kept. A sideways original is rotated with `jpegtran -perfect`, which fails rather than trim edge pixels; then the photo keeps its rotation tag. Existing final names are not overwritten.
- A PNG gets its capture dates in XMP as well as EXIF, because Windows shows no Date taken for a PNG that has only EXIF. Its other metadata and its image data are kept.
- A photo in another format, or a PNG whose metadata cannot be changed safely, is still saved, with only its file times set. At the end of the run the app alerts. If ExifTool is on `PATH`, the desktop app asks in a dialog, and the CLI asks when run from a terminal, whether ExifTool may write their capture dates. Otherwise it suggests running `retime` on the folder.
- The output folders and local UI dumps are ignored by Git. Do not add personal photos or UI captures to Git.
- Run `just check` for CLI/core validation or `just check-all` for both interfaces. Tests cover fake ADB execution, CLI/app plan parity, restart from a completion observer, confirmation-process exit, and Windows build-lock ownership/cleanup. The tests do not drive a real device, so check changes to navigation or download timing with a live emulator run.

## Maintenance boundaries

- `internal/scraper` is the engine. `scraper.Prepare` validates options into a data-only plan once; `scraper.Execute` runs it with fresh per-run resources. It owns shared limits, named scrape modes, tool discovery, ADB, photo dates and the activity, attendance and messages flows.
- `internal/alert` delivers toast, sound, popup and terminal alerts.
- `internal/cli` translates CLI flags, prints events and supplies process-scoped activity confirmation. The engine does not read terminal input.
- `internal/desktop` translates form values, persists settings and manages a concrete active-run handle. It releases the run slot before publishing completion; the old run's cleanup cannot overwrite a restarted run. It builds only with the `desktop` or `bindings` tag, so the CLI never compiles Wails.
- `cmd/little-taps-cli` is the CLI entrypoint. The root `main.go` (tag `desktop`) embeds `frontend/dist` and opens the window; `bindings.go` (tag `bindings`) is what Wails builds to generate frontend bindings, without assets or a window. Wails builds from the repository root, so the desktop entrypoint stays there.
- Keep new core behavior available through the CLI. Add app controls when they help the normal workflow; the app does not need a control for every advanced flag.
- Build and distribute both executables when publishing a release. A desktop build failure should not prevent building or distributing the CLI.
