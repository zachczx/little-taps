package scraper

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeEmptyFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTakeStockAttendance(t *testing.T) {
	dir := t.TempDir()
	writeEmptyFiles(t, dir,
		"2026-12-02_0826_sign-in.jpg",
		"2026-12-02_1709_sign-out.jpg",
		"2026-12-01_0831_sign-in.no-photo.txt",
		"2026-12-01_1719_sign-out.png",
		"2025-11-03_0800_left.jpg", // earlier side names
		"2026-12-03_0815_sign-in.no-photo.txt",
		"2026-12-03_0815_sign-in.jpg", // a photo saved after its note
		".download-1.part.jpg",        // staging files are not counted
		"notes.txt", "2026-13-01_0800_sign-in.jpg", "2026-12-04_2500_sign-in.jpg",
	)
	if err := os.Mkdir(filepath.Join(dir, "2026-12-05_0800_sign-in.jpg"), 0o700); err != nil {
		t.Fatal(err)
	}
	stock, err := TakeStock(dir, AttendanceMode)
	if err != nil {
		t.Fatal(err)
	}
	want := []AttendanceDay{
		{Date: "2025-11-03", SignIn: &AttendanceEntry{Status: "photo", Time: "08:00", File: "2025-11-03_0800_left.jpg"}},
		{Date: "2026-12-01",
			SignIn:  &AttendanceEntry{Status: "missing", Time: "08:31", File: "2026-12-01_0831_sign-in.no-photo.txt"},
			SignOut: &AttendanceEntry{Status: "photo", Time: "17:19", File: "2026-12-01_1719_sign-out.png"}},
		{Date: "2026-12-02",
			SignIn:  &AttendanceEntry{Status: "photo", Time: "08:26", File: "2026-12-02_0826_sign-in.jpg"},
			SignOut: &AttendanceEntry{Status: "photo", Time: "17:09", File: "2026-12-02_1709_sign-out.jpg"}},
		{Date: "2026-12-03", SignIn: &AttendanceEntry{Status: "photo", Time: "08:15", File: "2026-12-03_0815_sign-in.jpg"}},
	}
	if !reflect.DeepEqual(stock.Attendance, want) {
		t.Fatalf("attendance = %+v", stock.Attendance)
	}
	if stock.Other != 3 || len(stock.Activity) != 0 {
		t.Fatalf("other = %d, activity = %v", stock.Other, stock.Activity)
	}
}

func TestTakeStockActivity(t *testing.T) {
	dir := t.TempDir()
	writeEmptyFiles(t, dir,
		"2026-12-01_110000_000.jpg", "2026-12-01_110001_001.png", "2026-11-30_110000_000.jpg",
		"2026-12-01_0831_sign-in.jpg", "readme.md",
	)
	stock, err := TakeStock(dir, ActivityMode)
	if err != nil {
		t.Fatal(err)
	}
	want := []ActivityDay{{Date: "2026-11-30", Photos: 1}, {Date: "2026-12-01", Photos: 2}}
	if !reflect.DeepEqual(stock.Activity, want) || stock.Other != 2 || len(stock.Attendance) != 0 {
		t.Fatalf("stock = %+v", stock)
	}
}

func TestTakeStockRejectsMissingFolderAndMode(t *testing.T) {
	if _, err := TakeStock(filepath.Join(t.TempDir(), "absent"), AttendanceMode); err == nil {
		t.Fatal("a missing folder must be an error")
	}
	if _, err := TakeStock(t.TempDir(), Mode("other")); err == nil {
		t.Fatal("an unknown mode must be an error")
	}
}
