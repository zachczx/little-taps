package scraper

import (
	"path/filepath"
	"testing"
	"time"
)

func TestAttendanceProgressCountsCalendarDaysToTheEnd(t *testing.T) {
	sg, err := singapore()
	if err != nil {
		t.Fatal(err)
	}
	day := func(value string) time.Time {
		date, err := time.ParseInLocation("2006-01-02", value, sg)
		if err != nil {
			t.Fatal(err)
		}
		return date
	}
	first, end := day("2026-03-10"), day("2026-03-01")
	for _, test := range []struct {
		date        string
		done, total int
	}{
		{"2026-03-10", 0, 10},
		{"2026-03-06", 4, 10},
		{"2026-03-01", 9, 10},
	} {
		done, total := attendanceProgress(first, day(test.date), end)
		if done != test.done || total != test.total {
			t.Errorf("%s: got %d of %d, want %d of %d", test.date, done, total, test.done, test.total)
		}
	}
	if done, total := attendanceProgress(first, first, time.Time{}); done != 0 || total != 0 {
		t.Errorf("unknown end: got %d of %d, want 0 of 0", done, total)
	}
	if done, total := attendanceProgress(first, first, day("2026-03-11")); done != 0 || total != 0 {
		t.Errorf("end after the first date: got %d of %d, want 0 of 0", done, total)
	}
}

func TestAttendanceEndIsTheLaterOfStopDateAndYearFolder(t *testing.T) {
	sg, err := singapore()
	if err != nil {
		t.Fatal(err)
	}
	yearFolder := saveLayout{root: filepath.Join(t.TempDir(), "2026"), months: true}
	jan1 := time.Date(2026, time.January, 1, 0, 0, 0, 0, sg)
	until := time.Date(2026, time.February, 2, 0, 0, 0, 0, sg)
	before := time.Date(2025, time.December, 1, 0, 0, 0, 0, sg)

	if end := attendanceEnd(time.Time{}, saveLayout{root: t.TempDir()}, sg); !end.IsZero() {
		t.Errorf("no stop date or year folder: got %s, want none", end)
	}
	if end := attendanceEnd(until, saveLayout{root: t.TempDir()}, sg); !end.Equal(until) {
		t.Errorf("stop date only: got %s, want %s", end, until)
	}
	if end := attendanceEnd(time.Time{}, yearFolder, sg); !end.Equal(jan1) {
		t.Errorf("year folder only: got %s, want %s", end, jan1)
	}
	if end := attendanceEnd(until, yearFolder, sg); !end.Equal(until) {
		t.Errorf("stop date inside the year: got %s, want %s", end, until)
	}
	if end := attendanceEnd(before, yearFolder, sg); !end.Equal(jan1) {
		t.Errorf("stop date before the year: got %s, want %s", end, jan1)
	}
	// Without month folders a year-named folder does not end the run.
	plain := saveLayout{root: yearFolder.root}
	if end := attendanceEnd(time.Time{}, plain, sg); !end.IsZero() {
		t.Errorf("year folder without month folders: got %s, want none", end)
	}
}
