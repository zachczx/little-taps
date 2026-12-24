package scraper

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"little-taps/internal/proc"
)

// ExifTool is optional: the scraper writes JPEG and PNG dates itself and uses
// ExifTool, with the user's permission, only for photos it cannot date.
const exifToolTimeout = 30 * time.Second

func exifToolAvailable() bool {
	_, err := exec.LookPath("exiftool")
	return err == nil
}

// exifToolArgs writes the capture date to XMP as well as EXIF, because Windows
// shows no Date taken for a PNG that has it only in EXIF.
func exifToolArgs(file string, timestamp time.Time) []string {
	stamp := timestamp.Format("2006:01:02 15:04:05")
	fileStamp := timestamp.Format("2006:01:02 15:04:05-07:00")
	args := []string{
		"-overwrite_original",
		"-DateTimeOriginal=" + stamp,
		"-CreateDate=" + stamp,
		"-XMP-exif:DateTimeOriginal=" + stamp,
		"-FileModifyDate=" + fileStamp,
	}
	if runtime.GOOS == "windows" {
		args = append(args, "-FileCreateDate="+fileStamp)
	}
	return append(args, file)
}

// exifToolWrite sets a photo's capture dates and file times with ExifTool.
func exifToolWrite(ctx context.Context, file string, timestamp time.Time) error {
	callCtx, cancel := context.WithTimeout(ctx, exifToolTimeout)
	defer cancel()
	cmd := exec.CommandContext(callCtx, "exiftool", exifToolArgs(file, timestamp)...)
	proc.HideWindow(cmd)
	cmd.WaitDelay = 2 * time.Second
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ExifTool failed for %s: %w: %s", file, err, strings.TrimSpace(string(output)))
	}
	return nil
}
