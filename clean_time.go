package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// go run clean_time.go ./downloaded_photos/10
// Hard codes check in (left) and check out (right) timings.
// A few edge cases where there're 3 pics (2 check out), or there's 4 (check in, out, in, out)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: go run set_file_times.go <file_or_directory>")
		os.Exit(1)
	}

	path := os.Args[1]
	info, err := os.Stat(path)
	if err != nil {
		fmt.Printf("Error accessing path: %v\n", err)
		os.Exit(1)
	}

	if info.IsDir() {
		processDirectory(path)
	} else {
		processFile(path)
	}
}

func processDirectory(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		fmt.Printf("Error reading directory: %v\n", err)
		return
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		fullPath := filepath.Join(dir, entry.Name())
		processFile(fullPath)
	}
}

func processFile(filePath string) {
	filename := filepath.Base(filePath)

	// Parse date from filename (expecting YYYY-MM-DD at start)
	if len(filename) < 10 {
		fmt.Printf("Skipping %s: filename too short\n", filename)
		return
	}

	dateStr := filename[:10]
	date, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		fmt.Printf("Skipping %s: invalid date format\n", filename)
		return
	}

	// Singapore timezone (UTC+8)
	sgt, err := time.LoadLocation("Asia/Singapore")
	if err != nil {
		fmt.Printf("Error loading Singapore timezone: %v\n", err)
		return
	}

	var targetTime time.Time
	filenameLower := strings.ToLower(filename)

	if strings.Contains(filenameLower, "left") {
		// Set to 08:30 SGT
		targetTime = time.Date(date.Year(), date.Month(), date.Day(), 8, 30, 0, 0, sgt)
		fmt.Printf("Processing %s -> %s (left/morning)\n", filename, targetTime.Format("2006-01-02 15:04:05 MST"))
	} else if strings.Contains(filenameLower, "right") {
		// Set to 17:00 SGT
		targetTime = time.Date(date.Year(), date.Month(), date.Day(), 17, 0, 0, 0, sgt)
		fmt.Printf("Processing %s -> %s (right/evening)\n", filename, targetTime.Format("2006-01-02 15:04:05 MST"))
	} else {
		fmt.Printf("Skipping %s: no 'left' or 'right' keyword found\n", filename)
		return
	}

	// Set creation, access, and modification times on Windows
	err = setAllFileTimes(filePath, targetTime)
	if err != nil {
		fmt.Printf("Error setting file times for %s: %v\n", filename, err)
		return
	}

	// Set EXIF Date Taken for image files
	if isImageFile(filePath) {
		err = setExifDateTaken(filePath, targetTime)
		if err != nil {
			fmt.Printf("Warning: Could not set EXIF data for %s: %v\n", filename, err)
		} else {
			fmt.Printf("✓ Set EXIF Date Taken for %s\n", filename)
		}
	}

	fmt.Printf("✓ Successfully updated %s\n", filename)
}

func isImageFile(filePath string) bool {
	ext := strings.ToLower(filepath.Ext(filePath))
	imageExts := []string{".jpg", ".jpeg", ".png", ".tif", ".tiff", ".heic", ".heif"}
	for _, imgExt := range imageExts {
		if ext == imgExt {
			return true
		}
	}
	return false
}

func setExifDateTaken(filePath string, targetTime time.Time) error {
	// Check if exiftool is available
	_, err := exec.LookPath("exiftool")
	if err != nil {
		return fmt.Errorf("exiftool not found (install from https://exiftool.org)")
	}

	// Format: "2024:12:15 08:30:00"
	exifTime := targetTime.Format("2006:01:02 15:04:05")

	// Set DateTimeOriginal, CreateDate, and ModifyDate
	cmd := exec.Command("exiftool",
		"-overwrite_original",
		fmt.Sprintf("-DateTimeOriginal=%s", exifTime),
		fmt.Sprintf("-CreateDate=%s", exifTime),
		fmt.Sprintf("-ModifyDate=%s", exifTime),
		filePath,
	)

	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, string(output))
	}

	return nil
}

func setAllFileTimes(filePath string, targetTime time.Time) error {
	// Convert to Windows FILETIME
	ft := syscall.NsecToFiletime(targetTime.UnixNano())

	// Open file handle with write attributes permission
	pathPtr, err := syscall.UTF16PtrFromString(filePath)
	if err != nil {
		return err
	}

	handle, err := syscall.CreateFile(
		pathPtr,
		syscall.FILE_WRITE_ATTRIBUTES,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(handle)

	// Set creation time, access time, and modification time
	return syscall.SetFileTime(handle, &ft, &ft, &ft)
}
