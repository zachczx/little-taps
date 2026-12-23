package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"little-taps/internal/scraper"
)

const (
	programName = "little-taps-cli"
	// helpWidth keeps help inside a default 80-column terminal.
	helpWidth = 78
)

// command describes one command for the help text. flags returns a fresh flag
// set, so the help always lists the flags the command really takes.
type command struct {
	name    string
	forms   []string
	summary string
	flags   func() *flag.FlagSet
}

var commandGroups = []struct {
	title    string
	commands []command
}{
	{"Save photos", []command{
		{"attendance", []string{"attendance [flags]"},
			"Save each day's sign-in and sign-out photos, going back from the date the app shows.",
			func() *flag.FlagSet { return newScrapeFlags(scraper.AttendanceMode).set }},
		{"activity", []string{"activity [flags] YYYY-MM-DD", "activity --feed [flags] YYYY-MM"},
			"Save one day's activity photos from the photo open in the app. With --feed (beta), save every post of a month from the open Activities feed.",
			func() *flag.FlagSet { return newScrapeFlags(scraper.ActivityMode).set }},
		{"messages", []string{"messages [flags] YYYY-MM-DD"},
			"Save the chat with the school from this date on, from the chat open in the app: the staff's photos, videos and documents, and a text file of each day's messages.",
			func() *flag.FlagSet { return newScrapeFlags(scraper.MessagesMode).set }},
	}},
	{"Look after a save folder", []command{
		{"stocktake", []string{"stocktake [flags] FOLDER"},
			"List what a save folder holds, date by date.",
			func() *flag.FlagSet { return newStocktakeFlags(new(string)) }},
		{"organize", []string{"organize FOLDER"},
			"Move saved photos into month folders, 01 to 12.",
			func() *flag.FlagSet { return newFlagSet("organize") }},
		{"retime", []string{"retime FILE_OR_DIRECTORY"},
			"Set capture dates and file times from the photos' filenames.",
			func() *flag.FlagSet { return newFlagSet("retime") }},
	}},
	{"Check the setup", []command{
		{"doctor", []string{"doctor [flags]"},
			"Check ADB, the device and the screen a run would start from.",
			func() *flag.FlagSet { return newDoctorFlags(new(scraper.DoctorOptions), new(string)) }},
		{"alert-test", []string{"alert-test [flags]"},
			"Send a test alert.",
			func() *flag.FlagSet { return newAlertTestFlags(new(string)) }},
	}},
}

// flagValues names the value each flag takes. A flag that is not here is a
// switch.
var flagValues = map[string]string{
	"adb":               "PATH",
	"alert":             "MODE",
	"download-attempts": "N",
	"from":              "YYYY-MM-DD",
	"max-files":         "N",
	"max-pages":         "N",
	"max-photos":        "N",
	"mode":              "MODE",
	"output":            "FOLDER",
	"pace":              "X",
	"photo-source":      "SOURCE",
	"profile":           "NAME",
	"serial":            "ID",
	"stall-after":       "TIME",
	"start":             "HH:MM:SS",
	"until":             "DATE",
}

func findCommand(name string) (command, bool) {
	for _, group := range commandGroups {
		for _, cmd := range group.commands {
			if cmd.name == name {
				return cmd, true
			}
		}
	}
	return command{}, false
}

// newFlagSet returns a flag set that prints nothing itself: parseFlags turns
// its errors into one line, and Run prints the help.
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parseFlags parses args and points a mistyped flag at the command's help. It
// returns flag.ErrHelp unchanged when help was asked for.
func parseFlags(fs *flag.FlagSet, args []string) error {
	err := fs.Parse(args)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return err
	}
	return fmt.Errorf("%w\nRun %s %s --help for its flags", err, programName, fs.Name())
}

// printHelp lists every command under its group, with its flags by name only.
func printHelp(w io.Writer) {
	fmt.Fprintf(w, "Saves Small Wonder photos from an Android device over ADB.\n\nUsage: %s COMMAND [flags]\n", programName)
	for _, group := range commandGroups {
		fmt.Fprintf(w, "\n%s\n", group.title)
		for _, cmd := range group.commands {
			for _, form := range cmd.forms {
				fmt.Fprintf(w, "  %s\n", form)
			}
			printWrapped(w, "      ", strings.Fields(cmd.summary))
			var names []string
			cmd.flags().VisitAll(func(f *flag.Flag) { names = append(names, flagLabel(f)) })
			if len(names) > 0 {
				printWrapped(w, "      ", names)
			}
		}
	}
	fmt.Fprintf(w, "\nRun %s COMMAND --help for what each flag does.\nFor the desktop app, open little-taps.exe.\n", programName)
}

// printCommandHelp explains one command and each of its flags.
func printCommandHelp(w io.Writer, cmd command) {
	for i, form := range cmd.forms {
		lead := "Usage:"
		if i > 0 {
			lead = "      "
		}
		fmt.Fprintf(w, "%s %s %s\n", lead, programName, form)
	}
	fmt.Fprintln(w)
	printWrapped(w, "", strings.Fields(cmd.summary))
	first := true
	cmd.flags().VisitAll(func(f *flag.Flag) {
		if first {
			fmt.Fprintln(w, "\nFlags")
			first = false
		}
		fmt.Fprintf(w, "  %s\n", flagLabel(f))
		words := strings.Fields(f.Usage)
		words[0] = strings.ToUpper(words[0][:1]) + words[0][1:]
		if note := defaultNote(f); note != "" {
			words[len(words)-1] += "."
			words = append(words, strings.Fields(note)...)
		}
		printWrapped(w, "      ", words)
	})
}

// flagLabel is a flag as it is typed, with the value it takes.
func flagLabel(f *flag.Flag) string {
	if value := flagValues[f.Name]; value != "" {
		return "--" + f.Name + " " + value
	}
	return "--" + f.Name
}

// defaultNote says what a flag is when it is left out, or "" when that is
// nothing.
func defaultNote(f *flag.Flag) string {
	switch f.DefValue {
	case "", "false":
		return ""
	case "true":
		return "On by default; --" + f.Name + "=false turns it off."
	}
	if getter, ok := f.Value.(flag.Getter); ok {
		if d, ok := getter.Get().(time.Duration); ok {
			return "Default " + formatDuration(d) + "."
		}
	}
	return "Default " + f.DefValue + "."
}

// printWrapped writes words after indent on each line, breaking before
// helpWidth. A word may hold spaces, as a flag and its value do, and stays on
// one line.
func printWrapped(w io.Writer, indent string, words []string) {
	line := indent
	for _, word := range words {
		if line != indent && len(line)+1+len(word) > helpWidth {
			fmt.Fprintln(w, line)
			line = indent
		}
		if line != indent {
			line += " "
		}
		line += word
	}
	fmt.Fprintln(w, line)
}
