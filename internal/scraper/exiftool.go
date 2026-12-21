package scraper

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"small-app-scraper/internal/proc"
)

// ExifTool is optional: the scraper writes JPEG dates itself and uses
// ExifTool, with the user's permission, only for other formats.
const exifToolTimeout = 30 * time.Second

func exifToolAvailable() bool {
	_, err := exec.LookPath("exiftool")
	return err == nil
}

func exifToolArgs(file string, timestamp time.Time) []string {
	stamp := timestamp.Format("2006:01:02 15:04:05")
	fileStamp := timestamp.Format("2006:01:02 15:04:05-07:00")
	args := []string{
		"-overwrite_original",
		"-DateTimeOriginal=" + stamp,
		"-CreateDate=" + stamp,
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
