package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"time"
)

func main() {
	var err error
	if len(os.Args) == 1 || os.Args[1] == "gui" {
		err = runGUI()
	} else {
		err = run(os.Args[1:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return errors.New("choose a command")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	switch args[0] {
	case "attendance":
		fs := flag.NewFlagSet("attendance", flag.ContinueOnError)
		serial := fs.String("serial", "emulator-5554", "ADB device serial")
		adbPath := fs.String("adb", "", "path to adb executable (auto-detected if omitted)")
		profileName := fs.String("profile", "emulator", "coordinate profile: emulator or pixel8")
		output := fs.String("output", "downloaded_photos", "output directory")
		maxPages := fs.Int("max-pages", 100, "maximum attendance dates to visit")
		downloadAttempts := fs.Int("download-attempts", 3, "download taps per photo before stopping (1-10)")
		alertMode := fs.String("alert", "sound", "alert mode: sound, popup, terminal, or off")
		stallAfter := fs.Duration("stall-after", time.Minute, "alert after no progress for this long (0 disables stall alert)")
		until := fs.String("until", "", "stop after this date (YYYY-MM-DD)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 || *maxPages < 1 || *downloadAttempts < 1 || *downloadAttempts > 10 || *stallAfter < 0 {
			return errors.New("attendance requires --max-pages >= 1, --download-attempts between 1 and 10, and --stall-after >= 0")
		}
		notify, err := newNotifier(*alertMode)
		if err != nil {
			return err
		}
		profile, err := attendanceProfile(*profileName)
		if err != nil {
			return err
		}
		var untilDate time.Time
		if *until != "" {
			untilDate, err = time.Parse("2006-01-02", *until)
			if err != nil {
				return fmt.Errorf("invalid --until date: %w", err)
			}
		}
		executable, err := resolveADB(*adbPath)
		if err != nil {
			return err
		}
		if err := requireTools("exiftool"); err != nil {
			return err
		}
		adb := newADB(*serial, executable)
		if err := adb.checkDevice(ctx); err != nil {
			return err
		}
		return runAttendance(ctx, adb, profile, *output, *maxPages, *downloadAttempts, untilDate, notify, *stallAfter)
	case "activity":
		fs := flag.NewFlagSet("activity", flag.ContinueOnError)
		serial := fs.String("serial", "emulator-5554", "ADB device serial")
		adbPath := fs.String("adb", "", "path to adb executable (auto-detected if omitted)")
		output := fs.String("output", "downloaded_messages", "output directory")
		start := fs.String("start", "11:00:00", "first photo time in Singapore (HH:MM:SS)")
		maxPhotos := fs.Int("max-photos", 500, "maximum distinct photos to save")
		downloadAttempts := fs.Int("download-attempts", 3, "download taps per photo before stopping (1-10)")
		alertMode := fs.String("alert", "sound", "alert mode: sound, popup, terminal, or off")
		stallAfter := fs.Duration("stall-after", time.Minute, "alert after no progress for this long (0 disables stall alert)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 || *maxPhotos < 1 || *downloadAttempts < 1 || *downloadAttempts > 10 || *stallAfter < 0 {
			return errors.New("usage: activity [flags] YYYY-MM-DD (--max-photos >= 1, --download-attempts 1-10, --stall-after >= 0)")
		}
		notify, err := newNotifier(*alertMode)
		if err != nil {
			return err
		}
		startTime, err := parseActivityStart(fs.Arg(0), *start)
		if err != nil {
			return err
		}
		executable, err := resolveADB(*adbPath)
		if err != nil {
			return err
		}
		if err := requireTools("exiftool"); err != nil {
			return err
		}
		adb := newADB(*serial, executable)
		if err := adb.checkDevice(ctx); err != nil {
			return err
		}
		return runActivity(ctx, adb, *output, startTime, *maxPhotos, *downloadAttempts, notify, *stallAfter, true)
	case "retime":
		fs := flag.NewFlagSet("retime", flag.ContinueOnError)
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: retime FILE_OR_DIRECTORY")
		}
		if runtime.GOOS != "windows" {
			return errors.New("retime requires Windows to set creation, access and modification times")
		}
		if err := requireTools("exiftool"); err != nil {
			return err
		}
		return runRetime(ctx, fs.Arg(0))
	case "alert-test":
		fs := flag.NewFlagSet("alert-test", flag.ContinueOnError)
		alertMode := fs.String("alert", "sound", "alert mode: sound, popup, terminal, or off")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return errors.New("alert-test accepts no positional arguments")
		}
		notify, err := newNotifier(*alertMode)
		if err != nil {
			return err
		}
		notify.Alert("This is a test alert from the Small Wonder scraper.")
		return nil
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func requireTools(names ...string) error {
	for _, name := range names {
		if _, err := exec.LookPath(name); err != nil {
			return fmt.Errorf("%s is required on PATH: %w", name, err)
		}
	}
	return nil
}

func resolveADB(explicit string) (string, error) {
	if explicit != "" {
		resolved, err := exec.LookPath(explicit)
		if err != nil {
			return "", fmt.Errorf("--adb %q: %w", explicit, err)
		}
		return resolved, nil
	}
	if resolved, err := exec.LookPath("adb"); err == nil {
		return resolved, nil
	}
	name := "adb"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	var candidates []string
	for _, root := range []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT")} {
		if root != "" {
			candidates = append(candidates, filepath.Join(root, "platform-tools", name))
		}
	}
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		candidates = append(candidates, filepath.Join(localAppData, "Android", "Sdk", "platform-tools", name))
	}
	for _, candidate := range candidates {
		if resolved, err := exec.LookPath(candidate); err == nil {
			return resolved, nil
		}
	}
	return "", errors.New("adb not found on PATH or in the Android SDK; use --adb PATH")
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage: small-app-scraper [gui|attendance|activity|retime|alert-test] [flags]")
	fmt.Fprintln(os.Stderr, "  gui (default) opens the desktop window")
	fmt.Fprintln(os.Stderr, "  attendance [--serial ID] [--adb PATH] [--download-attempts N] [--alert sound|popup|terminal|off] [--stall-after 1m] [--profile emulator|pixel8] [--max-pages N] [--until YYYY-MM-DD]")
	fmt.Fprintln(os.Stderr, "  activity [--serial ID] [--adb PATH] [--download-attempts N] [--alert sound|popup|terminal|off] [--stall-after 1m] [--start HH:MM:SS] [--max-photos N] YYYY-MM-DD")
	fmt.Fprintln(os.Stderr, "  retime FILE_OR_DIRECTORY")
	fmt.Fprintln(os.Stderr, "  alert-test [--alert sound|popup|terminal|off]")
}
