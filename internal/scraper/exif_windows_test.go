package scraper

import (
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWritePhotoDatesWhileThePhotoIsOpen(t *testing.T) {
	t.Parallel()
	stamp := time.Date(2026, 4, 8, 17, 0, 8, 0, time.UTC)
	for name, test := range map[string]struct {
		readOnly bool
		held     time.Duration // 0 is until the end
		wantErr  bool
		atMost   time.Duration
	}{
		"closed soon": {held: 250 * time.Millisecond},
		"kept open":   {wantErr: true},
		"read-only":   {readOnly: true, wantErr: true, atMost: replaceWait * (replaceAttempts - 1)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			file := filepath.Join(dir, "photo.jpg")
			if err := os.WriteFile(file, encodeJPEG(t, color.White), 0o600); err != nil {
				t.Fatal(err)
			}
			if test.readOnly {
				if err := os.Chmod(file, 0o400); err != nil {
					t.Fatal(err)
				}
				defer os.Chmod(file, 0o600)
			} else {
				reader, err := os.Open(file)
				if err != nil {
					t.Fatal(err)
				}
				defer reader.Close()
				if test.held > 0 {
					time.AfterFunc(test.held, func() { reader.Close() })
				}
			}
			start := time.Now()
			err := writePhotoDates(file, stamp)
			if (err != nil) != test.wantErr {
				t.Fatalf("writePhotoDates = %v, want an error: %v", err, test.wantErr)
			}
			if took := time.Since(start); test.atMost > 0 && took >= test.atMost {
				t.Errorf("took %s, want it to give up at once", took)
			}
			captured, ok, err := ReadCaptureTime(file)
			if err != nil || ok == test.wantErr {
				t.Errorf("captured at %v, %v, %v", captured, ok, err)
			}
			if names, err := filesIn(dir); err != nil || len(names) != 1 {
				t.Errorf("files left = %v, %v", names, err)
			}
		})
	}
}
