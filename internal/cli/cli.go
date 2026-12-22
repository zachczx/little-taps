// Package cli parses command-line arguments into scraper runs and prints run events.
package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"little-taps/internal/alert"
	"little-taps/internal/scraper"
)

func Run(args []string) error {
	if len(args) == 0 {
		usage()
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	switch args[0] {
	case "attendance", "activity":
		options, yes, err := ParseScrapeArgs(args)
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		if err != nil {
			return err
		}
		interaction := scraper.Interaction{Report: printCLIEvent, WaitForAlerts: true}
		if options.Mode == scraper.ActivityMode && !options.Feed && !yes {
			interaction.ConfirmActivity = confirmActivityStart
		}
		if stdinIsTerminal() {
			interaction.ConfirmExifTool = confirmExifTool
			interaction.ConfirmMissingPhoto = confirmMissingPhoto
		}
		plan, err := scraper.Prepare(options)
		if err != nil {
			return err
		}
		return scraper.Execute(ctx, plan, interaction)
	case "retime":
		fs := flag.NewFlagSet("retime", flag.ContinueOnError)
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: retime FILE_OR_DIRECTORY")
		}
		return scraper.Retime(ctx, fs.Arg(0))
	case "stocktake":
		fs := flag.NewFlagSet("stocktake", flag.ContinueOnError)
		mode := fs.String("mode", string(scraper.AttendanceMode), "what the folder holds: attendance or activity")
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: stocktake [--mode attendance|activity] FOLDER")
		}
		stock, err := scraper.TakeStock(fs.Arg(0), scraper.Mode(*mode))
		if err != nil {
			return err
		}
		printStocktake(os.Stdout, stock)
		return nil
	case "organize":
		fs := flag.NewFlagSet("organize", flag.ContinueOnError)
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: organize FOLDER")
		}
		result, err := scraper.MoveIntoMonthFolders(fs.Arg(0))
		printOrganized(os.Stdout, result)
		return err
	case "doctor":
		fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
		serial := fs.String("serial", "emulator-5554", "ADB device serial")
		adbPath := fs.String("adb", "", "path to adb executable (auto-detected if omitted)")
		mode := fs.String("mode", string(scraper.AttendanceMode), "mode to check: attendance or activity")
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
		switch scraper.Mode(*mode) {
		case scraper.ActivityMode, scraper.AttendanceMode:
		default:
			return fmt.Errorf("invalid --mode %q: use attendance or activity", *mode)
		}
		return scraper.Doctor(ctx, scraper.DoctorOptions{
			Serial:  *serial,
			ADBPath: *adbPath,
			Mode:    scraper.Mode(*mode),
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
		notify, err := alert.New(*alertMode)
		if err != nil {
			return err
		}
		notify.Alert("This is a test alert from Little Taps.")
		notify.Wait()
		return nil
	case "help", "-h", "--help":
		usage()
		return nil
	case "gui":
		return errors.New("desktop window is not included in this CLI build; open little-taps.exe or run wails build")
	default:
		usage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func ParseScrapeArgs(args []string) (scraper.Options, bool, error) {
	if len(args) == 0 {
		return scraper.Options{}, false, errors.New("choose attendance or activity")
	}
	mode := scraper.Mode(args[0])
	switch mode {
	case scraper.ActivityMode, scraper.AttendanceMode:
	default:
		return scraper.Options{}, false, errors.New("choose attendance or activity")
	}
	options := scraper.DefaultOptions(mode)
	fs := flag.NewFlagSet(string(options.Mode), flag.ContinueOnError)
	fs.StringVar(&options.Serial, "serial", options.Serial, "ADB device serial")
	fs.StringVar(&options.ADBPath, "adb", options.ADBPath, "path to adb executable (auto-detected if omitted)")
	fs.StringVar(&options.Output, "output", options.Output, "output directory")
	fs.IntVar(&options.DownloadAttempts, "download-attempts", options.DownloadAttempts, "download taps per photo before stopping (1-10)")
	fs.Float64Var(&options.Pace, "pace", options.Pace, "scale waits for the app to settle (0.5-3; above 1 is slower, for a slow emulator)")
	photoSource := string(options.PhotoSource)
	fs.StringVar(&photoSource, "photo-source", photoSource, "photo to save: original (the server's file) or recompressed (the app's copy in Pictures)")
	fs.StringVar(&options.Alert, "alert", options.Alert, "alert mode: toast, sound, popup, terminal, or off")
	fs.DurationVar(&options.StallAfter, "stall-after", options.StallAfter, "alert after no progress for this long (0-24h; 0 disables stall alert)")
	fs.BoolVar(&options.MonthFolders, "month-folders", options.MonthFolders, "save each photo in a subfolder of the output named for its month (01-12)")
	yes := false
	switch options.Mode {
	case scraper.ActivityMode:
		fs.StringVar(&options.StartTime, "start", options.StartTime, "first photo time in Singapore (HH:MM:SS)")
		fs.IntVar(&options.MaxItems, "max-photos", options.MaxItems, "maximum distinct photos to save (1-10000)")
		fs.BoolVar(&yes, "yes", false, "start without the Enter prompt; open the first unsaved photo beforehand")
		fs.BoolVar(&options.Feed, "feed", options.Feed, "(beta) walk the open Activities feed and save every post of a month, given as YYYY-MM instead of a date")
		fs.StringVar(&options.FeedFrom, "from", options.FeedFrom, "with --feed, resume at this day (YYYY-MM-DD) and go on to older ones")
		fs.StringVar(&options.FeedUntil, "until", options.FeedUntil, "with --feed, go on to older months, up to and including this one (YYYY-MM)")
		fs.BoolVar(&options.FeedCheck, "check", options.FeedCheck, "with --feed, save nothing: compare how many photos each day has in the app with the output directory")
	case scraper.AttendanceMode:
		fs.StringVar(&options.Profile, "profile", options.Profile, "coordinate profile: emulator or pixel8pro")
		fs.IntVar(&options.MaxItems, "max-pages", options.MaxItems, "maximum attendance dates to visit (1-10000)")
		fs.StringVar(&options.Until, "until", options.Until, "stop after this date (YYYY-MM-DD)")
		fs.BoolVar(&options.SkipWeekends, "skip-weekends", options.SkipWeekends, "go from Monday straight to Friday without opening Saturday and Sunday")
		fs.BoolVar(&options.Continue, "continue", options.Continue, "go back to the earliest date already saved and carry on from there")
		fs.BoolVar(&options.SkipHolidays, "skip-holidays", options.SkipHolidays, "go past Singapore public holidays without opening them")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return options, yes, err
	}
	options.PhotoSource = scraper.PhotoSource(photoSource)
	switch options.Mode {
	case scraper.ActivityMode:
		if options.FeedFrom != "" && !options.Feed {
			return options, yes, errors.New("--from needs --feed")
		}
		if options.FeedUntil != "" && !options.Feed {
			return options, yes, errors.New("--until needs --feed")
		}
		if options.FeedCheck && !options.Feed {
			return options, yes, errors.New("--check needs --feed")
		}
		switch {
		case options.Feed && fs.NArg() == 1:
			options.Month = fs.Arg(0)
		case fs.NArg() == 1:
			options.Date = fs.Arg(0)
		default:
			return options, yes, errors.New("usage: activity [flags] YYYY-MM-DD, or activity --feed [flags] YYYY-MM")
		}
	case scraper.AttendanceMode:
		if fs.NArg() != 0 {
			return options, yes, errors.New("usage: attendance [flags]")
		}
	}
	return options, yes, nil
}

func printCLIEvent(event scraper.Event) {
	printCLIEventTo(os.Stdout, os.Stderr, event)
}

func printCLIEventTo(stdout, stderr io.Writer, event scraper.Event) {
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
// cmd/little-taps-cli owns that exit. This helper must not be used by a long-lived host.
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

// stdinIsTerminal reports whether someone can answer a prompt, so a scripted
// run never waits on one.
func stdinIsTerminal() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// confirmExifTool asks at the end of a run whether ExifTool may write capture
// dates into photos that are not JPEGs. Like confirmActivityStart, it is only
// for a CLI command that exits after the run.
func confirmExifTool(ctx context.Context, count int) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	fmt.Fprintf(os.Stdout, "Write capture dates into %d PNG or GIF photo(s) with ExifTool? [y/N] ", count)
	reply, ok, err := readReply(ctx)
	if err != nil || !ok {
		return false, err
	}
	return reply == "y" || reply == "yes", nil
}

// confirmMissingPhoto asks in the terminal about an attendance photo that did
// not download. Closed input stops the run rather than guessing.
func confirmMissingPhoto(ctx context.Context, photo scraper.MissingPhoto) (scraper.MissingPhotoAnswer, error) {
	fmt.Fprintf(os.Stdout, "\nThe %s photo for %s (%s) did not download. Check the app on the device.\n", photo.Side, photo.Date, photo.Time)
	for {
		fmt.Fprint(os.Stdout, "[m] it is missing in the app: note it and continue; [r] try again; [s] stop the run: ")
		reply, ok, err := readReply(ctx)
		if err != nil {
			return "", err
		}
		if !ok {
			return scraper.StopOnMissingPhoto, nil
		}
		switch reply {
		case "m", "missing":
			return scraper.PhotoMissingInApp, nil
		case "r", "retry":
			return scraper.RetryMissingPhoto, nil
		case "s", "stop":
			return scraper.StopOnMissingPhoto, nil
		}
	}
}

// readReply reads one lower-cased line from standard input; ok is false when
// the input is closed without one.
func readReply(ctx context.Context) (reply string, ok bool, err error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	type answer struct {
		text string
		err  error
	}
	read := make(chan answer, 1)
	go func() {
		text, err := bufio.NewReader(os.Stdin).ReadString('\n')
		read <- answer{text, err}
	}()
	select {
	case <-ctx.Done():
		return "", false, ctx.Err()
	case got := <-read:
		if got.err != nil && got.text == "" {
			return "", false, nil
		}
		return strings.ToLower(strings.TrimSpace(got.text)), true, nil
	}
}

// printStocktake lists a save folder's photos and notes by date.
func printStocktake(w io.Writer, stock scraper.Stocktake) {
	describe := func(entry *scraper.AttendanceEntry) string {
		switch {
		case entry == nil:
			return "none"
		case entry.Status == "missing":
			return "no photo (" + entry.Time + ")"
		default:
			return "photo (" + entry.Time + ")"
		}
	}
	switch stock.Mode {
	case scraper.AttendanceMode:
		both, noted := 0, 0
		for _, day := range stock.Attendance {
			fmt.Fprintf(w, "%s  sign-in: %-18s sign-out: %s\n", day.Date, describe(day.SignIn), describe(day.SignOut))
			if day.SignIn != nil && day.SignIn.Status == "photo" && day.SignOut != nil && day.SignOut.Status == "photo" {
				both++
			}
			if day.SignIn != nil && day.SignIn.Status == "missing" || day.SignOut != nil && day.SignOut.Status == "missing" {
				noted++
			}
		}
		fmt.Fprintf(w, "%d dates: %d with both photos, %d with a no-photo note\n", len(stock.Attendance), both, noted)
	case scraper.ActivityMode:
		total := 0
		for _, day := range stock.Activity {
			fmt.Fprintf(w, "%s  %d photo(s)\n", day.Date, day.Photos)
			total += day.Photos
		}
		fmt.Fprintf(w, "%d dates, %d photos\n", len(stock.Activity), total)
	}
	if len(stock.Months) > 0 {
		fmt.Fprintf(w, "Read month folders %s too\n", strings.Join(stock.Months, ", "))
	}
	if len(stock.Misplaced) > 0 {
		where := "month folder"
		if stock.Year != 0 {
			where = fmt.Sprintf("month or %d folder", stock.Year)
		}
		fmt.Fprintf(w, "%d file(s) in the wrong %s:\n", len(stock.Misplaced), where)
		for _, path := range stock.Misplaced {
			fmt.Fprintf(w, "  %s\n", path)
		}
	}
	if stock.Other > 0 {
		fmt.Fprintf(w, "%d other file(s) not named by the scraper\n", stock.Other)
	}
}

func printOrganized(w io.Writer, result scraper.Organized) {
	fmt.Fprintf(w, "Moved %d file(s) into month folders\n", result.Moved)
	if len(result.Conflicts) > 0 {
		fmt.Fprintf(w, "Left %d file(s) whose month folder already has a file of that name:\n", len(result.Conflicts))
		for _, path := range result.Conflicts {
			fmt.Fprintf(w, "  %s\n", path)
		}
	}
	if len(result.OtherYear) > 0 {
		fmt.Fprintf(w, "Left %d file(s) from another year; move them to that year's folder:\n", len(result.OtherYear))
		for _, path := range result.OtherYear {
			fmt.Fprintf(w, "  %s\n", path)
		}
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage: little-taps-cli [attendance|activity|stocktake|organize|doctor|retime|alert-test] [flags]")
	fmt.Fprintln(os.Stderr, "  CLI build; open little-taps.exe for the desktop app")
	fmt.Fprintln(os.Stderr, "  attendance [--serial ID] [--adb PATH] [--download-attempts N] [--alert toast|sound|popup|terminal|off] [--stall-after 1m] [--pace 1] [--photo-source original|recompressed] [--profile emulator|pixel8pro] [--max-pages N] [--until YYYY-MM-DD] [--skip-weekends=false] [--skip-holidays=false] [--continue] [--month-folders]")
	fmt.Fprintln(os.Stderr, "  activity [--serial ID] [--adb PATH] [--download-attempts N] [--alert toast|sound|popup|terminal|off] [--stall-after 1m] [--pace 1] [--photo-source original|recompressed] [--start HH:MM:SS] [--max-photos N] [--month-folders] [--yes] YYYY-MM-DD")
	fmt.Fprintln(os.Stderr, "  activity --feed [--serial ID] [--adb PATH] [--download-attempts N] [--alert ...] [--stall-after 1m] [--pace 1] [--photo-source ...] [--max-photos N] [--month-folders] [--from YYYY-MM-DD] YYYY-MM   (beta: walks the Activities feed)")
	fmt.Fprintln(os.Stderr, "  activity --feed --check [--serial ID] [--adb PATH] [--output FOLDER] [--from YYYY-MM-DD] YYYY-MM   (beta: compares the app's photo counts with FOLDER, saves nothing)")
	fmt.Fprintln(os.Stderr, "  stocktake [--mode attendance|activity] FOLDER")
	fmt.Fprintln(os.Stderr, "  organize FOLDER")
	fmt.Fprintln(os.Stderr, "  doctor [--serial ID] [--adb PATH] [--mode attendance|activity] [--profile emulator|pixel8pro]")
	fmt.Fprintln(os.Stderr, "  retime FILE_OR_DIRECTORY")
	fmt.Fprintln(os.Stderr, "  alert-test [--alert toast|sound|popup|terminal|off]")
}
