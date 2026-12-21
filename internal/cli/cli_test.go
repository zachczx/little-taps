package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"small-app-scraper/internal/scraper"
)

// TestMain doubles as the subprocess for the confirmation tests.
func TestMain(m *testing.M) {
	if mode := os.Getenv("SCRAPER_TEST_CONFIRMATION"); mode != "" {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if mode == "cancel" {
			timer := time.AfterFunc(100*time.Millisecond, cancel)
			defer timer.Stop()
		}
		err := confirmActivityStart(ctx, 3)
		switch mode {
		case "enter":
			if err != nil {
				os.Exit(2)
			}
		case "eof":
			if !errors.Is(err, io.EOF) {
				os.Exit(2)
			}
		case "cancel":
			if !errors.Is(err, context.Canceled) {
				os.Exit(2)
			}
		default:
			os.Exit(2)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestCLIConfirmationProcessExits(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"enter", "eof", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, executable)
			command.Env = append(os.Environ(), "SCRAPER_TEST_CONFIRMATION="+mode)
			switch mode {
			case "enter":
				command.Stdin = strings.NewReader("\n")
			case "eof":
				command.Stdin = strings.NewReader("")
			case "cancel":
				// Keep stdin open and empty: only cancellation/process exit can finish.
				input, err := command.StdinPipe()
				if err != nil {
					t.Fatal(err)
				}
				defer input.Close()
			}
			output, err := command.CombinedOutput()
			if err != nil || ctx.Err() != nil || !strings.Contains(string(output), "photo #3") {
				t.Fatalf("confirmation process did not exit cleanly: %v, %s", err, output)
			}
		})
	}
}

func TestParseScrapeArgs(t *testing.T) {
	options, yes, err := ParseScrapeArgs([]string{"activity", "--yes", "--stall-after", "1500ms", "--pace", "1.5", "--photo-source", "recompressed", "2025-12-19"})
	if err != nil || !yes || options.Date != "2025-12-19" || options.StallAfter != 1500*time.Millisecond || options.Pace != 1.5 ||
		options.PhotoSource != scraper.RecompressedPhotos {
		t.Fatalf("lost CLI options: %+v, %v, %v", options, yes, err)
	}
	attendance, _, err := ParseScrapeArgs([]string{"attendance"})
	if err != nil || !attendance.SkipWeekends {
		t.Fatalf("attendance must skip weekends by default: %+v, %v", attendance, err)
	}
	attendance, _, err = ParseScrapeArgs([]string{"attendance", "--skip-weekends=false"})
	if err != nil || attendance.SkipWeekends {
		t.Fatalf("--skip-weekends=false was ignored: %+v, %v", attendance, err)
	}
	for _, args := range [][]string{{}, {"other"}, {"activity"}, {"activity", "2025-12-19", "extra"}, {"attendance", "extra"}} {
		if _, _, err := ParseScrapeArgs(args); err == nil {
			t.Fatalf("accepted invalid command: %v", args)
		}
	}
}

func TestCLIEventStreams(t *testing.T) {
	var stdout, stderr bytes.Buffer
	printCLIEventTo(&stdout, &stderr, scraper.Event{Kind: "saved", Message: "Saved photo", File: "photos/a.png"})
	printCLIEventTo(&stdout, &stderr, scraper.Event{Kind: "warning", Message: "Cleanup failed"})
	printCLIEventTo(&stdout, &stderr, scraper.Event{Kind: "alert", Message: "Stopped"})
	if stdout.String() != "Saved photo: photos/a.png\n" || stderr.String() != "Warning: Cleanup failed\nALERT: Stopped\n" {
		t.Fatalf("events went to wrong streams: stdout %q, stderr %q", stdout.String(), stderr.String())
	}
}
