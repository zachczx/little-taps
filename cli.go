package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
)

func runCLI(args []string) error {
	if len(args) == 0 {
		usage()
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	switch args[0] {
	case "attendance", "activity":
		options, yes, err := parseScrapeArgs(args)
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		if err != nil {
			return err
		}
		interaction := scrapeInteraction{Report: printCLIEvent, WaitForAlerts: true}
		if options.Mode == activityMode && !yes {
			interaction.ConfirmActivity = confirmActivityStart
		}
		plan, err := prepareScrape(options)
		if err != nil {
			return err
		}
		return executeScrape(ctx, plan, interaction)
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
	case "doctor":
		fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
		serial := fs.String("serial", "emulator-5554", "ADB device serial")
		adbPath := fs.String("adb", "", "path to adb executable (auto-detected if omitted)")
		mode := fs.String("mode", string(attendanceMode), "mode to check: attendance or activity")
		profile := fs.String("profile", "emulator", "coordinate profile: emulator or pixel8pro")
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if fs.NArg() != 0 {
			return errors.New("usage: doctor [--serial ID] [--adb PATH] [--mode attendance|activity] [--profile emulator|pixel8pro]")
		}
		switch scrapeMode(*mode) {
		case activityMode, attendanceMode:
		default:
			return fmt.Errorf("invalid --mode %q: use attendance or activity", *mode)
		}
		return runDoctor(ctx, doctorOptions{
			Serial:  *serial,
			ADBPath: *adbPath,
			Mode:    scrapeMode(*mode),
			Profile: *profile,
		}, printCLIEvent)
	case "alert-test":
		fs := flag.NewFlagSet("alert-test", flag.ContinueOnError)
		alertMode := fs.String("alert", "toast", "alert mode: toast, sound, popup, terminal, or off")
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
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
		notify.Wait()
		return nil
	case "help", "-h", "--help":
		usage()
		return nil
	case "gui":
		return errors.New("desktop window is not included in this CLI build; open small-wonder-scraper.exe or run wails build")
	default:
		usage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func parseScrapeArgs(args []string) (scrapeOptions, bool, error) {
	if len(args) == 0 {
		return scrapeOptions{}, false, errors.New("choose attendance or activity")
	}
	mode := scrapeMode(args[0])
	switch mode {
	case activityMode, attendanceMode:
	default:
		return scrapeOptions{}, false, errors.New("choose attendance or activity")
	}
	options := defaultScrapeOptions(mode)
	fs := flag.NewFlagSet(string(options.Mode), flag.ContinueOnError)
	fs.StringVar(&options.Serial, "serial", options.Serial, "ADB device serial")
	fs.StringVar(&options.ADBPath, "adb", options.ADBPath, "path to adb executable (auto-detected if omitted)")
	fs.StringVar(&options.Output, "output", options.Output, "output directory")
	fs.IntVar(&options.DownloadAttempts, "download-attempts", options.DownloadAttempts, "download taps per photo before stopping (1-10)")
	fs.StringVar(&options.Alert, "alert", options.Alert, "alert mode: toast, sound, popup, terminal, or off")
	fs.DurationVar(&options.StallAfter, "stall-after", options.StallAfter, "alert after no progress for this long (0-24h; 0 disables stall alert)")
	yes := false
	switch options.Mode {
	case activityMode:
		fs.StringVar(&options.StartTime, "start", options.StartTime, "first photo time in Singapore (HH:MM:SS)")
		fs.IntVar(&options.MaxItems, "max-photos", options.MaxItems, "maximum distinct photos to save (1-10000)")
		fs.BoolVar(&yes, "yes", false, "start without the Enter prompt; open the first unsaved photo beforehand")
	case attendanceMode:
		fs.StringVar(&options.Profile, "profile", options.Profile, "coordinate profile: emulator or pixel8pro")
		fs.IntVar(&options.MaxItems, "max-pages", options.MaxItems, "maximum attendance dates to visit (1-10000)")
		fs.StringVar(&options.Until, "until", options.Until, "stop after this date (YYYY-MM-DD)")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return options, yes, err
	}
	switch options.Mode {
	case activityMode:
		if fs.NArg() != 1 {
			return options, yes, errors.New("usage: activity [flags] YYYY-MM-DD")
		}
		options.Date = fs.Arg(0)
	case attendanceMode:
		if fs.NArg() != 0 {
			return options, yes, errors.New("usage: attendance [flags]")
		}
	}
	return options, yes, nil
}

func printCLIEvent(event runEvent) {
	printCLIEventTo(os.Stdout, os.Stderr, event)
}

func printCLIEventTo(stdout, stderr io.Writer, event runEvent) {
	output := stdout
	if event.Kind == "alert" || event.Kind == "warning" || event.Kind == "error" {
		output = stderr
	}
	message := event.Message
	if event.Kind == "alert" {
		message = "ALERT: " + message
	} else if event.Kind == "warning" {
		message = "Warning: " + message
	}
	if event.File != "" {
		message += ": " + event.File
	}
	fmt.Fprintln(output, message)
}

// confirmActivityStart is called once by a CLI command that exits after it returns.
// A terminal read cannot be interrupted through io.Reader. On cancellation the
// stdin goroutine remains blocked until input, EOF, or command-process exit;
// main_cli.go owns that exit. This helper must not be used by a long-lived host.
func confirmActivityStart(ctx context.Context, photo int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "Open activity photo #%d (the first unsaved photo), then press Enter to start.\n", photo)
	read := make(chan error, 1)
	go func() {
		_, err := bufio.NewReader(os.Stdin).ReadString('\n')
		read <- err
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-read:
		if err != nil {
			return fmt.Errorf("read start confirmation: %w", err)
		}
		return ctx.Err()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage: small-app-scraper [attendance|activity|doctor|retime|alert-test] [flags]")
	fmt.Fprintln(os.Stderr, "  CLI build; open small-wonder-scraper.exe for the desktop app")
	fmt.Fprintln(os.Stderr, "  attendance [--serial ID] [--adb PATH] [--download-attempts N] [--alert toast|sound|popup|terminal|off] [--stall-after 1m] [--profile emulator|pixel8pro] [--max-pages N] [--until YYYY-MM-DD]")
	fmt.Fprintln(os.Stderr, "  activity [--serial ID] [--adb PATH] [--download-attempts N] [--alert toast|sound|popup|terminal|off] [--stall-after 1m] [--start HH:MM:SS] [--max-photos N] [--yes] YYYY-MM-DD")
	fmt.Fprintln(os.Stderr, "  doctor [--serial ID] [--adb PATH] [--mode attendance|activity] [--profile emulator|pixel8pro]")
	fmt.Fprintln(os.Stderr, "  retime FILE_OR_DIRECTORY")
	fmt.Fprintln(os.Stderr, "  alert-test [--alert toast|sound|popup|terminal|off]")
}
