package scraper

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mustDate(text string) time.Time {
	date, err := time.ParseInLocation("2006-01-02", text, time.Local)
	if err != nil {
		panic(err)
	}
	return date
}

func TestSaveLayout(t *testing.T) {
	root := filepath.Join("Photos", "2026")
	date := mustDate("2026-03-09")
	flat := saveLayout{root: root}
	if flat.dir(date) != root || len(flat.lookIn(date)) != 1 || flat.outsideYear(mustDate("2025-12-31")) != nil {
		t.Fatalf("flat layout should save in, and only look in, the chosen folder")
	}
	months := saveLayout{root: root, months: true}
	if got, want := months.dir(date), filepath.Join(root, "03"); got != want {
		t.Fatalf("dir = %q, want %q", got, want)
	}
	if got := months.lookIn(date); len(got) != 2 || got[0] != filepath.Join(root, "03") || got[1] != root {
		t.Fatalf("lookIn = %v, want the month folder then the chosen folder", got)
	}
	if err := months.outsideYear(date); err != nil {
		t.Fatalf("2026 date in 2026 folder: %v", err)
	}
	if err := months.outsideYear(mustDate("2025-12-31")); err == nil || !strings.Contains(err.Error(), "outside the 2026 folder") {
		t.Fatalf("2025 date in 2026 folder: %v", err)
	}
	if err := (saveLayout{root: "Photos", months: true}).outsideYear(mustDate("2025-12-31")); err != nil {
		t.Fatalf("a folder not named for a year takes any date: %v", err)
	}
}

func TestFolderNames(t *testing.T) {
	for name, want := range map[string]int{"2026": 2026, filepath.Join("a", "2025") + string(filepath.Separator): 2025, "26": 0, "Photos": 0, "0999": 0} {
		if got := folderYear(name); got != want {
			t.Errorf("folderYear(%q) = %d, want %d", name, got, want)
		}
	}
	for name, want := range map[string]int{"01": 1, "12": 12, "00": 0, "13": 0, "1": 0, "Jan": 0} {
		if got := monthFolderNumber(name); got != want {
			t.Errorf("monthFolderNumber(%q) = %d, want %d", name, got, want)
		}
	}
}

func TestPrepareRejectsActivityOutsideYearFolder(t *testing.T) {
	options := DefaultOptions(ActivityMode)
	options.Output, options.MonthFolders, options.Date = filepath.Join(t.TempDir(), "2026"), true, "2025-12-19"
	if _, err := Prepare(options); err == nil || !strings.Contains(err.Error(), "outside the 2026 folder") {
		t.Fatalf("Prepare = %v, want an error about the year folder", err)
	}
	options.MonthFolders = false
	if _, err := Prepare(options); err != nil {
		t.Fatalf("without month folders the year is not checked: %v", err)
	}
}

func TestFindActivityResumeInMonthFolder(t *testing.T) {
	root := t.TempDir()
	start, err := ParseActivityStart("2025-12-19", "11:00:00")
	if err != nil {
		t.Fatal(err)
	}
	layout := saveLayout{root: root, months: true}
	if count, _, err := findActivityResume(layout, start); err != nil || count != 0 {
		t.Fatalf("missing month folder: %d, %v", count, err)
	}
	month := filepath.Join(root, "12")
	if err := os.MkdirAll(month, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"2025-12-19_110000_000.jpg", "2025-12-19_110001_001.jpg"} {
		if err := os.WriteFile(filepath.Join(month, name), []byte("photo"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	count, last, err := findActivityResume(layout, start)
	if err != nil || count != 2 || last != filepath.Join(month, "2025-12-19_110001_001.jpg") {
		t.Fatalf("unexpected resume: %d, %q, %v", count, last, err)
	}
	// Photos for the date left in the chosen folder would split the sequence.
	if err := os.WriteFile(filepath.Join(root, "2025-12-19_110002_002.jpg"), []byte("photo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := findActivityResume(layout, start); err == nil || !strings.Contains(err.Error(), "move them into") {
		t.Fatalf("photos outside the month folder: %v", err)
	}
}

func TestAttendanceSkipsPhotoSavedBeforeMonthFolders(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "2025-12-19_0845_sign-in.jpg"), []byte("photo"), 0o600); err != nil {
		t.Fatal(err)
	}
	adb := &adbClient{pace: MinPace, runFn: func(_ context.Context, args ...string) ([]byte, error) {
		return nil, fmt.Errorf("unexpected ADB command: %s", strings.Join(args, " "))
	}}
	profile, err := attendanceProfile("emulator")
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2025, 12, 19, 8, 45, 0, 0, time.Local)
	layout := saveLayout{root: root, months: true}
	if err := downloadAttendancePhoto(context.Background(), adb, nil, profile, layout, mustDate("2025-12-19"), signInSide, profile.signIn, stamp, 1, attendanceHooks{}); err != nil {
		t.Fatalf("photo in the chosen folder should be skipped: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "12")); !os.IsNotExist(err) {
		t.Fatalf("a skipped photo should not create its month folder: %v", err)
	}
}
