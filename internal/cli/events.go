package cli

import (
	"fmt"
	"io"
	"os"

	"little-taps/internal/scraper"
)

// eventMark is the sign in front of an event's message and its ANSI colour.
type eventMark struct{ sign, colour string }

const (
	green  = "32"
	yellow = "33"
	red    = "31"
)

// Events without a mark, such as progress, are indented to line up.
var eventMarks = map[string]eventMark{
	"saved":    {"✓", green},
	"finished": {"✓", green},
	"retry":    {"!", yellow},
	"warning":  {"!", yellow},
	"alert":    {"!", yellow},
	"question": {"!", yellow},
	"stopped":  {"!", yellow},
	"error":    {"✗", red},
}

// eventPrinter writes run events, with warnings and errors on stderr. Each
// stream is coloured only when it is a terminal.
type eventPrinter struct {
	stdout, stderr             io.Writer
	colourStdout, colourStderr bool
}

func terminalPrinter() eventPrinter {
	return eventPrinter{
		stdout: os.Stdout, stderr: os.Stderr,
		colourStdout: usesColour(os.Stdout), colourStderr: usesColour(os.Stderr),
	}
}

// usesColour reports whether file is a terminal that takes ANSI colours and
// the user has not turned them off (https://no-color.org).
func usesColour(file *os.File) bool {
	return os.Getenv("NO_COLOR") == "" && isTerminal(file) && enableANSI(file)
}

func (p eventPrinter) print(event scraper.Event) {
	output, colour := p.stdout, p.colourStdout
	message := event.Message
	switch event.Kind {
	case "alert":
		output, colour = p.stderr, p.colourStderr
		message = "ALERT: " + message
	case "warning":
		output, colour = p.stderr, p.colourStderr
		message = "Warning: " + message
	case "error":
		output, colour = p.stderr, p.colourStderr
	}
	if event.File != "" {
		message += ": " + event.File
	}
	fmt.Fprintln(output, markLine(event.Kind, message, colour))
}

func markLine(kind, message string, colour bool) string {
	mark, ok := eventMarks[kind]
	if !ok {
		return "  " + message
	}
	if colour {
		return "\x1b[" + mark.colour + "m" + mark.sign + "\x1b[0m " + message
	}
	return mark.sign + " " + message
}

// PrintError writes the error that ended a command.
func PrintError(err error) {
	fmt.Fprintln(os.Stderr, markLine("error", "Error: "+err.Error(), usesColour(os.Stderr)))
}
