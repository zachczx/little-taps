# Product

<!-- impeccable:product-schema 1 -->

## Platform

Windows desktop app and CLI

## Stack

One Go scraper engine with two supported interfaces: an independent CLI and an optional Wails desktop shell with plain Svelte and JavaScript.

## Users

The owner runs the Small Wonder Android app in an emulator and saves attendance and activity photos that they previously downloaded manually.

## Product Purpose

Start a bounded scrape, see whether it is making progress, retry a missing download, stop it safely, and get an alert when it finishes or stalls.

## Operating Context

The app operates a signed-in Android emulator through ADB and writes photo timestamps itself, offering ExifTool only for photos that are not JPEGs or PNGs. The owner opens the correct screen in Small Wonder before starting each workflow. Recorded tap coordinates target an emulated Pixel 8 Pro; a separate attendance profile, `pixel8pro`, targets a physical Pixel 8 Pro.

## Capabilities and Constraints

- Activity and attendance downloads, retries, duplicate detection, timestamp writing, stall and stop alerts, and a CLI timestamp repair command already exist.
- Activity requires the first unsaved photo to be open. Attendance requires the attendance grid to be open.
- Downloaded photos and Android UI captures contain personal data and stay outside Git.
- Changes to navigation or timing need a live emulator run before they count as verified.

## Evidence on Hand

The Go CLI, Wails/Svelte desktop interface and shared scraper tests are in this repository. CLI/app input parity and runner behavior are covered without a live device. The owner uses the desktop app for real runs against the emulator, which is where navigation and timing are checked.

## Product Principles

- Make the current run and its next required action obvious.
- Show real device and scraper states, including errors and retries.
- Keep advanced controls available without crowding the normal run path.
- Preserve the command line workflow for automation and troubleshooting.
- Keep validation and scraper behavior in the shared Go runner. Both interfaces translate inputs and present results.
- Keep CLI builds independent of desktop tooling. The app covers common workflows; advanced commands may remain CLI-only.
