package scraper

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Organized reports what MoveIntoMonthFolders did.
type Organized struct {
	Folder string `json:"folder"`
	// Moved counts the files moved into their month folders.
	Moved int `json:"moved"`
	// Conflicts lists files left where they were because their month folder
	// already holds a file of the same name.
	Conflicts []string `json:"conflicts"`
	// OtherYear lists files left where they were because their dates are
	// from another year than the year folder they are in.
	OtherYear []string `json:"otherYear"`
}

// MoveIntoMonthFolders moves the photos and no-photo notes the scraper named
// into the month folders, 01 to 12, of folder: those saved straight into
// folder and those in the wrong month folder. Other files are not touched.
// It holds the folder's run lock, so it cannot move files under a run.
func MoveIntoMonthFolders(folder string) (Organized, error) {
	result := Organized{Folder: folder, Conflicts: []string{}, OtherYear: []string{}}
	info, err := os.Stat(folder)
	if err != nil {
		return result, err
	}
	if !info.IsDir() {
		return result, fmt.Errorf("%s is not a folder", folder)
	}
	release, err := lockFile(filepath.Join(folder, outputLockName))
	if errors.Is(err, errAlreadyLocked) {
		return result, fmt.Errorf("a run is using %s; wait for it to finish", folder)
	}
	if err != nil {
		return result, fmt.Errorf("lock folder: %w", err)
	}
	defer release()
	files, _, err := stockFiles(folder)
	if err != nil {
		return result, err
	}
	year := folderYear(folder)
	var failures []error
	for _, file := range files {
		date, ok := scraperFileDate(file.name)
		if !ok {
			continue
		}
		if year != 0 && date[:4] != fmt.Sprint(year) {
			result.OtherYear = append(result.OtherYear, file.path)
			continue
		}
		month := date[5:7]
		if file.month != 0 && fmt.Sprintf("%02d", file.month) == month {
			continue
		}
		from := filepath.Join(folder, filepath.FromSlash(file.path))
		to := filepath.Join(folder, month, file.name)
		if _, err := os.Lstat(to); err == nil {
			result.Conflicts = append(result.Conflicts, file.path)
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			failures = append(failures, err)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			failures = append(failures, err)
			continue
		}
		// A rename within the folder keeps the file's times.
		if err := os.Rename(from, to); err != nil {
			failures = append(failures, err)
			continue
		}
		result.Moved++
	}
	return result, errors.Join(failures...)
}

// scraperFileDate is the date of an attendance photo or note, or of an
// activity photo, video, post picture or note, or a file of a messages run,
// named by the scraper.
func scraperFileDate(name string) (string, bool) {
	if date, _, _, ok := parseAttendanceName(name); ok {
		return date, true
	}
	if date, ok := parseNotSavedNote(name); ok {
		return date, true
	}
	if date, ok := parseShotName(name); ok {
		return date, true
	}
	if date, ok := parseChatPictureName(name); ok {
		return date, true
	}
	if date, ok := parseDocumentName(name); ok {
		return date, true
	}
	if date, _, ok := parseChatTextName(name); ok {
		return date, true
	}
	return parseActivityName(name)
}
