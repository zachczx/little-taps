# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Stack

Go scraper, Wails desktop shell, and plain Svelte with JavaScript. The CLI remains available.

## Users

The owner runs the Small Wonder Android app in an emulator and saves attendance and activity photos that they previously downloaded manually.

## Product Purpose

Start a bounded scrape, see whether it is making progress, retry a missing download, stop it safely, and get an alert when it finishes or stalls.

## Operating Context

The app operates a signed-in Android emulator through ADB and writes timestamps through ExifTool. The owner opens the correct screen in Small Wonder before starting each workflow. Recorded tap coordinates target an emulated Pixel 8 Pro; a separate Pixel 8 attendance profile exists.

## Capabilities and Constraints

- Activity and attendance downloads, retries, duplicate detection, timestamp writing, stall and stop alerts, and a CLI timestamp repair command already exist.
- Activity requires the first unsaved photo to be open. Attendance requires the attendance grid to be open.
- Downloaded photos and Android UI captures contain personal data and stay outside Git.
- A live emulator run is required before treating navigation and timing as verified.

## Evidence on Hand

The Go CLI and its tests are in this repository. There is no approved brand asset or existing graphical interface.

## Product Principles

- Make the current run and its next required action obvious.
- Show real device and scraper states, including errors and retries.
- Keep advanced controls available without crowding the normal run path.
- Preserve the command line workflow for automation and troubleshooting.
