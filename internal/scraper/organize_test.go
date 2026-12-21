package scraper

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMoveIntoMonthFolders(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "2026")
	writeTree(t, folder, map[string]string{
		"2026-01-05_0830_sign-in.jpg":           "flat attendance",
		"2026-01-05_1800_sign-out.no-photo.txt": "flat note",
		"2026-02-02_110000_000.jpg":             "flat activity",
		"03/2026-04-01_0900_sign-in.jpg":        "wrong month",
		"03/2026-03-09_0831_sign-in.jpg":        "already filed",
		"2025-12-31_0900_sign-in.jpg":           "other year",
		"2026-03-09_0831_sign-in.jpg":           "same name as a filed photo",
		"notes.txt":                             "not the scraper's",
		"Holiday/2026-05-05_0900_sign-in.jpg":   "not a month folder",
	})
	stamp := time.Date(2026, 1, 5, 8, 30, 0, 0, time.Local)
	if err := os.Chtimes(filepath.Join(folder, "2026-01-05_0830_sign-in.jpg"), stamp, stamp); err != nil {
		t.Fatal(err)
	}
	result, err := MoveIntoMonthFolders(folder)
	if err != nil {
		t.Fatal(err)
	}
	if result.Moved != 4 {
		t.Fatalf("moved %d, want 4: %+v", result.Moved, result)
	}
	if got := strings.Join(result.Conflicts, ","); got != "2026-03-09_0831_sign-in.jpg" {
		t.Fatalf("conflicts = %s", got)
	}
	if got := strings.Join(result.OtherYear, ","); got != "2025-12-31_0900_sign-in.jpg" {
		t.Fatalf("other year = %s", got)
	}
	for _, name := range []string{
		"01/2026-01-05_0830_sign-in.jpg", "01/2026-01-05_1800_sign-out.no-photo.txt",
		"02/2026-02-02_110000_000.jpg", "04/2026-04-01_0900_sign-in.jpg",
		"notes.txt", "Holiday/2026-05-05_0900_sign-in.jpg", "2026-03-09_0831_sign-in.jpg",
	} {
		if _, err := os.Stat(filepath.Join(folder, filepath.FromSlash(name))); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	info, err := os.Stat(filepath.Join(folder, "01", "2026-01-05_0830_sign-in.jpg"))
	if err != nil || !info.ModTime().Equal(stamp) {
		t.Fatalf("moved photo lost its time: %v, %v", info.ModTime(), err)
	}
	stock, err := TakeStock(folder, AttendanceMode)
	if err != nil {
		t.Fatal(err)
	}
	// Left behind: the other year's photo and the conflict.
	if stock.Unfiled != 2 {
		t.Fatalf("unfiled = %d, want 2", stock.Unfiled)
	}
}

func TestMoveIntoMonthFoldersWaitsForRun(t *testing.T) {
	folder := t.TempDir()
	release, err := acquireRunLocks(folder, "organize-test")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := MoveIntoMonthFolders(folder); err == nil || !strings.Contains(err.Error(), "a run is using") {
		t.Fatalf("moved files under a run: %v", err)
	}
}

func TestRetimeReadsMonthFolders(t *testing.T) {
	t.Setenv(AppDataDirEnv, t.TempDir())
	folder := t.TempDir()
	photo := filepath.Join(folder, "12", "2025-12-19_0845_sign-in.jpg")
	if err := os.MkdirAll(filepath.Dir(photo), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(photo, encodeJPEG(t, color.RGBA{B: 200, A: 255}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Retime(context.Background(), folder); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(photo)
	if err != nil {
		t.Fatal(err)
	}
	location, err := singapore()
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2025, 12, 19, 8, 45, 0, 0, location); !info.ModTime().Equal(want) {
		t.Fatalf("month folder photo time = %v, want %v", info.ModTime(), want)
	}
}

func TestRemoveStagedDownloadsInMonthFolders(t *testing.T) {
	folder := t.TempDir()
	writeTree(t, folder, map[string]string{
		".download-1.part":               "",
		"12/.exif-2.tmp":                 "",
		"12/2025-12-19_0845_sign-in.jpg": "keep",
		"Other/.exif-3.tmp":              "not a month folder",
	})
	removed, err := removeStagedDownloads(folder)
	if err != nil || removed != 2 {
		t.Fatalf("removed %d, %v; want 2", removed, err)
	}
	if _, err := os.Stat(filepath.Join(folder, "Other", ".exif-3.tmp")); err != nil {
		t.Fatalf("touched a folder that is not a month folder: %v", err)
	}
}
