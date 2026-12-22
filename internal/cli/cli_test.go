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

	"little-taps/internal/scraper"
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
	if err != nil || !attendance.SkipWeekends || !attendance.SkipHolidays {
		t.Fatalf("attendance must skip weekends and holidays by default: %+v, %v", attendance, err)
	}
	attendance, _, err = ParseScrapeArgs([]string{"attendance", "--skip-weekends=false"})
	if err != nil || attendance.SkipWeekends {
		t.Fatalf("--skip-weekends=false was ignored: %+v, %v", attendance, err)
	}
	if attendance.Continue {
		t.Fatal("continue must be off by default")
	}
	if continued, _, err := ParseScrapeArgs([]string{"attendance", "--continue"}); err != nil || !continued.Continue {
		t.Fatalf("--continue was ignored: %+v, %v", continued, err)
	}
	if attendance.MonthFolders {
		t.Fatal("month folders must be off by default")
	}
	activity, _, err := ParseScrapeArgs([]string{"activity", "--month-folders", "2025-12-19"})
	if err != nil || !activity.MonthFolders {
		t.Fatalf("--month-folders was ignored: %+v, %v", activity, err)
	}
	feed, _, err := ParseScrapeArgs([]string{"activity", "--feed", "--max-photos", "2000", "2026-11"})
	if err != nil || !feed.Feed || feed.Month != "2026-11" || feed.Date != "" || feed.MaxItems != 2000 {
		t.Fatalf("--feed was not read: %+v, %v", feed, err)
	}
	for _, args := range [][]string{{}, {"other"}, {"activity"}, {"activity", "--feed"}, {"activity", "--check", "2025-12-19"}, {"activity", "--until", "2025-11", "2025-12-19"}, {"activity", "2025-12-19", "extra"}, {"attendance", "extra"}} {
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

func TestPrintStocktake(t *testing.T) {
	var out strings.Builder
	printStocktake(&out, scraper.Stocktake{Mode: scraper.AttendanceMode, Other: 1, Year: 2026,
		Months: []string{"11", "12"}, Misplaced: []string{"11/2026-12-03_0830_sign-in.jpg"}, Attendance: []scraper.AttendanceDay{
			{Date: "2026-12-01", SignIn: &scraper.AttendanceEntry{Status: "missing", Time: "08:31"}, SignOut: &scraper.AttendanceEntry{Status: "photo", Time: "17:19"}},
			{Date: "2026-12-02", SignIn: &scraper.AttendanceEntry{Status: "photo", Time: "08:26"}, SignOut: &scraper.AttendanceEntry{Status: "photo", Time: "17:09"}},
		}})
	text := out.String()
	for _, want := range []string{"2026-12-01  sign-in: no photo (08:31)", "sign-out: photo (17:19)", "2 dates: 1 with both photos, 1 with a no-photo note", "1 other file(s)", "Read month folders 11, 12", "1 file(s) in the wrong month or 2026 folder:\n  11/2026-12-03_0830_sign-in.jpg"} {
		if !strings.Contains(text, want) {
			t.Fatalf("output lacks %q:\n%s", want, text)
		}
	}
}

func TestPrintOrganized(t *testing.T) {
	var out strings.Builder
	printOrganized(&out, scraper.Organized{Moved: 3, Conflicts: []string{"a.jpg"}, OtherYear: []string{"2025-12-31_0900_sign-in.jpg"}})
	text := out.String()
	for _, want := range []string{"Moved 3 file(s)", "Left 1 file(s) whose month folder", "  a.jpg", "from another year", "  2025-12-31_0900_sign-in.jpg"} {
		if !strings.Contains(text, want) {
			t.Fatalf("output lacks %q:\n%s", want, text)
		}
	}
}
