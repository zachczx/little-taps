package scraper

import (
	"bytes"
	"context"
	"fmt"
	"image/color"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
)

// fakeDeviceFiles is an ADB stand-in that serves size checks, pulls and
// guarded deletes from an in-memory set of device files.
func fakeDeviceFiles(t *testing.T, files map[string][]byte, pulled *[]string, removed *[]string) *adbClient {
	t.Helper()
	return &adbClient{runFn: func(_ context.Context, args ...string) ([]byte, error) {
		switch {
		case args[0] == "pull":
			*pulled = append(*pulled, args[1])
			data, ok := files[args[1]]
			if !ok {
				return nil, fmt.Errorf("no such device file %s", args[1])
			}
			return nil, os.WriteFile(args[2], data, 0o600)
		case args[0] == "shell" && strings.HasPrefix(args[1], "if [ -f "):
			for remote, data := range files {
				if strings.HasPrefix(args[1], "if [ -f "+shellQuote(remote)+" ]") {
					return fmt.Appendf(nil, "%d\n", len(data)), nil
				}
			}
			return []byte("missing\n"), nil
		case args[0] == "shell" && strings.HasPrefix(args[1], "s=$(wc -c < "):
			for remote := range files {
				if strings.Contains(args[1], "rm -- "+shellQuote(remote)) {
					*removed = append(*removed, remote)
					return []byte("removed\n"), nil
				}
			}
			t.Fatalf("cleanup of unknown file: %v", args)
		}
		t.Fatalf("unexpected ADB command: %v", args)
		return nil, nil
	}}
}

func TestAppCopyName(t *testing.T) {
	for name, want := range map[string]string{
		"1797832095107.png.jpg": "1797832095107.png",
		"photo.jpg":             "photo.jpg",
		"a.b.c.jpg":             "a.b.c",
	} {
		if got := appCopyName(name); got != want {
			t.Errorf("appCopyName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestStagePhotoPullsAppCopy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		original := encodeJPEG(t, color.RGBA{R: 200, A: 255})
		reencoded := []byte("smaller re-encoded copy")
		picturesFile := path.Join(picturesDir, "123.png.jpg")
		appFile := path.Join(appDownloadDir, "123.png")
		files := map[string][]byte{picturesFile: reencoded, appFile: original}
		var pulled, removed []string
		var warnings []string
		adb := fakeDeviceFiles(t, files, &pulled, &removed)
		adb.report = func(event Event) {
			if event.Kind == "warning" {
				warnings = append(warnings, event.Message)
			}
		}

		staged, photo, err := stagePhoto(context.Background(), adb, t.TempDir(), "123.png.jpg")
		if err != nil {
			t.Fatal(err)
		}
		if len(pulled) != 1 || pulled[0] != appFile {
			t.Fatalf("expected only the app copy to be pulled, got %v", pulled)
		}
		data, err := os.ReadFile(staged)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data, original) {
			t.Fatal("staged photo is not the app copy's bytes")
		}
		if photo.ext != ".jpg" || filepath.Ext(staged) != ".jpg" {
			t.Fatalf("expected .jpg from the contents, got ext %q and staged %q", photo.ext, staged)
		}
		if len(warnings) != 0 {
			t.Fatalf("unexpected warnings: %v", warnings)
		}

		if err := adb.removeDownload(context.Background(), photo); err != nil {
			t.Fatal(err)
		}
		if len(removed) != 2 || removed[0] != appFile || removed[1] != picturesFile {
			t.Fatalf("expected both device copies removed, got %v", removed)
		}
	})
}

func TestStagePhotoFallsBackToPicturesCopy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reencoded := encodeJPEG(t, color.RGBA{B: 200, A: 255})
		files := map[string][]byte{
			path.Join(picturesDir, "1.png.jpg"): reencoded,
			path.Join(picturesDir, "2.png.jpg"): reencoded,
		}
		var pulled, removed []string
		warnings := 0
		adb := fakeDeviceFiles(t, files, &pulled, &removed)
		adb.report = func(event Event) {
			if event.Kind == "warning" {
				warnings++
			}
		}
		output := t.TempDir()
		for _, name := range []string{"1.png.jpg", "2.png.jpg"} {
			staged, photo, err := stagePhoto(context.Background(), adb, output, name)
			if err != nil {
				t.Fatal(err)
			}
			if photo.source != path.Join(picturesDir, name) || filepath.Ext(staged) != ".jpg" {
				t.Fatalf("expected the Pictures copy as a .jpg, got %+v staged %q", photo, staged)
			}
			if err := adb.removeDownload(context.Background(), photo); err != nil {
				t.Fatal(err)
			}
		}
		if warnings != 1 {
			t.Fatalf("expected one fallback warning per run, got %d", warnings)
		}
		if len(removed) != 2 {
			t.Fatalf("expected only the Pictures copies removed, got %v", removed)
		}
	})
}

func TestImageExtUsesContents(t *testing.T) {
	dir := t.TempDir()
	for name, test := range map[string]struct {
		data []byte
		want string
	}{
		"jpeg":    {encodeJPEG(t, color.White), ".jpg"},
		"png":     {[]byte("\x89PNG\r\n\x1a\nrest"), ".png"},
		"gif":     {[]byte("GIF89a"), ".gif"},
		"unknown": {[]byte("xy"), ".webp"},
	} {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, test.data, 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := imageExt(file, ".webp")
		if err != nil {
			t.Fatal(err)
		}
		if got != test.want {
			t.Errorf("%s: got %q, want %q", name, got, test.want)
		}
	}
}
