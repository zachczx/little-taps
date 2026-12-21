package scraper

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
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
	want := []ActivityDay{
		{Date: "2026-11-30", Photos: 1, Files: []string{"2026-11-30_110000_000.jpg"}},
		{Date: "2026-12-01", Photos: 2, Files: []string{"2026-12-01_110000_000.jpg", "2026-12-01_110001_001.png"}},
	}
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

func TestTakeStockReadsMonthFolders(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "2026")
	for _, name := range []string{
		"2026-01-05_0830_sign-in.jpg",    // saved before month folders
		"03/2026-03-09_0831_sign-in.jpg", // in its month folder
		"03/2026-03-09_1802_sign-out.no-photo.txt",
		"03/2026-04-01_0900_sign-in.jpg",      // wrong month folder
		"12/2025-12-31_0900_sign-in.jpg",      // wrong year folder
		"Holiday/2026-02-02_0900_sign-in.jpg", // not a month folder: not read
	} {
		path := filepath.Join(folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stock, err := TakeStock(folder, AttendanceMode)
	if err != nil {
		t.Fatal(err)
	}
	if stock.Year != 2026 || strings.Join(stock.Months, ",") != "03,12" {
		t.Fatalf("year %d, months %v", stock.Year, stock.Months)
	}
	dates := []string{}
	for _, day := range stock.Attendance {
		dates = append(dates, day.Date)
	}
	if got := strings.Join(dates, ","); got != "2025-12-31,2026-01-05,2026-03-09,2026-04-01" {
		t.Fatalf("dates = %s", got)
	}
	march := stock.Attendance[2]
	if march.SignIn == nil || march.SignIn.File != "03/2026-03-09_0831_sign-in.jpg" || march.SignOut == nil || march.SignOut.Status != "missing" {
		t.Fatalf("march = %+v", march)
	}
	if got := strings.Join(stock.Misplaced, ","); got != "03/2026-04-01_0900_sign-in.jpg,12/2025-12-31_0900_sign-in.jpg" {
		t.Fatalf("misplaced = %s", got)
	}
}
