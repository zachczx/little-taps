package scraper

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// noPhotoNoteSuffix ends the note written for an attendance photo that the
// app showed a time for but that did not download.
const noPhotoNoteSuffix = ".no-photo.txt"

// AttendanceEntry is what a folder holds for one side of an attendance date.
type AttendanceEntry struct {
	// Status is "photo" for a saved photo or "missing" for a no-photo note.
	Status string `json:"status"`
	// Time is HH:MM from the filename.
	Time string `json:"time"`
	File string `json:"file"`
}

// AttendanceDay is what a folder holds for one attendance date.
type AttendanceDay struct {
	Date    string           `json:"date"`
	SignIn  *AttendanceEntry `json:"signIn,omitempty"`
	SignOut *AttendanceEntry `json:"signOut,omitempty"`
}

// ActivityDay is what a folder holds for one activity date, or for one date of
// messages. Photos counts its photos and videos.
type ActivityDay struct {
	Date   string   `json:"date"`
	Photos int      `json:"photos"`
	Files  []string `json:"files,omitempty"`
	// Posts lists the pictures of the day's posts, or of its messages, which are
	// not counted as photos.
	Posts []string `json:"posts,omitempty"`
	// NotSaved lists the notes for videos, or files of messages, that could not
	// be saved.
	NotSaved []string `json:"notSaved,omitempty"`
	// Documents lists the documents and pictures of announcements in a day's
	// messages, and Text is the text file with what was written.
	// Partial is the text of a day a run stopped in.
	Documents []string `json:"documents,omitempty"`
	Text      string   `json:"text,omitempty"`
	Partial   string   `json:"partial,omitempty"`
}

// Stocktake lists what a save folder already holds, read from filenames.
type Stocktake struct {
	Mode       Mode            `json:"mode"`
	Folder     string          `json:"folder"`
	Attendance []AttendanceDay `json:"attendance"`
	Activity   []ActivityDay   `json:"activity"`
	// Other counts files whose names the scraper did not write.
	Other int `json:"other"`
	// Year is the year the folder is named for, such as 2026, or 0.
	Year int `json:"year"`
	// Months lists the month folders, 01 to 12, that were read too.
	Months []string `json:"months"`
	// Misplaced lists files in a month folder, or a year folder, that their
	// dates do not belong in.
	Misplaced []string `json:"misplaced"`
	// Unfiled counts photos and notes saved straight into the folder, not in
	// a month folder.
	Unfiled int `json:"unfiled"`
	// Holidays are the Singapore public holidays known, for the calendar.
	Holidays []Holiday `json:"holidays"`
}

// stockFile is a file found in the folder or one of its month folders.
type stockFile struct {
	name  string // the filename
	path  string // relative to the folder, such as 03/name.jpg
	month int    // the month folder it is in, or 0
}

// TakeStock reads a save folder and reports, by date, the photos and
// no-photo notes the scraper wrote there. Dates are sorted oldest first.
func TakeStock(folder string, mode Mode) (Stocktake, error) {
	result := Stocktake{Mode: mode, Folder: folder, Attendance: []AttendanceDay{}, Activity: []ActivityDay{},
		Year: folderYear(folder), Months: []string{}, Misplaced: []string{}, Holidays: PublicHolidays()}
	switch mode {
	case ActivityMode, AttendanceMode, MessagesMode:
	default:
		return result, fmt.Errorf("unsupported scrape mode %q", mode)
	}
	files, months, err := stockFiles(folder)
	if err != nil {
		return result, err
	}
	result.Months = months
	attendance := map[string]*AttendanceDay{}
	activity := map[string]*ActivityDay{}
	for _, file := range files {
		name := file.name
		switch mode {
		case AttendanceMode:
			date, side, entryInfo, ok := parseAttendanceName(name)
			if !ok {
				result.Other++
				continue
			}
			entryInfo.File = file.path
			if file.month == 0 {
				result.Unfiled++
			}
			if !belongsIn(date, file.month, result.Year) {
				result.Misplaced = append(result.Misplaced, file.path)
			}
			day := attendance[date]
			if day == nil {
				day = &AttendanceDay{Date: date}
				attendance[date] = day
			}
			slot := &day.SignIn
			if side == signOutSide.name {
				slot = &day.SignOut
			}
			// A saved photo outranks a note for the same side.
			if *slot == nil || (*slot).Status == "missing" && entryInfo.Status == "photo" {
				*slot = &entryInfo
			}
		case ActivityMode, MessagesMode:
			date, saved := parseActivityName(name)
			shot, noted, document, text, whole := false, false, false, false, false
			if !saved && mode == ActivityMode {
				date, shot = parseShotName(name)
			}
			if !saved && mode == MessagesMode {
				date, shot = parseChatPictureName(name)
			}
			if !saved && !shot {
				date, noted = parseNotSavedNote(name)
			}
			if !saved && !shot && !noted && mode == MessagesMode {
				if date, whole, text = parseChatTextName(name); !text {
					date, document = parseDocumentName(name)
				}
			}
			if !saved && !shot && !noted && !document && !text {
				result.Other++
				continue
			}
			if !belongsIn(date, file.month, result.Year) {
				result.Misplaced = append(result.Misplaced, file.path)
			}
			if file.month == 0 {
				result.Unfiled++
			}
			day := activity[date]
			if day == nil {
				day = &ActivityDay{Date: date}
				activity[date] = day
			}
			switch {
			case saved:
				day.Photos++
				day.Files = append(day.Files, file.path)
			case shot:
				day.Posts = append(day.Posts, file.path)
			case document:
				day.Documents = append(day.Documents, file.path)
			case text && !whole:
				day.Partial = file.path
			case text:
				day.Text = file.path
			default:
				day.NotSaved = append(day.NotSaved, file.path)
			}
		}
	}
	for _, day := range attendance {
		result.Attendance = append(result.Attendance, *day)
	}
	sort.Slice(result.Attendance, func(i, j int) bool { return result.Attendance[i].Date < result.Attendance[j].Date })
	for _, day := range activity {
		sort.Strings(day.Files)
		// Without the extension, a minute's second post, _post-2, is after its first.
		sort.Slice(day.Posts, func(i, j int) bool {
			return strings.TrimSuffix(day.Posts[i], filepath.Ext(day.Posts[i])) < strings.TrimSuffix(day.Posts[j], filepath.Ext(day.Posts[j]))
		})
		sort.Strings(day.NotSaved)
		sort.Strings(day.Documents)
		result.Activity = append(result.Activity, *day)
	}
	sort.Slice(result.Activity, func(i, j int) bool { return result.Activity[i].Date < result.Activity[j].Date })
	return result, nil
}

// earliestSaved is the earliest attendance date with a photo or note in
// folder or its month folders. A missing folder has none.
func earliestSaved(folder string) (time.Time, bool, error) {
	stock, err := TakeStock(folder, AttendanceMode)
	if errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, false, nil
	}
	if err != nil || len(stock.Attendance) == 0 {
		return time.Time{}, false, err
	}
	date, err := parseAttendanceDate(stock.Attendance[0].Date)
	return date, err == nil, err
}

// stockFiles lists the files in folder and in its month folders, 01 to 12,
// one level down, and the month folders it found.
func stockFiles(folder string) ([]stockFile, []string, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, nil, err
	}
	var files []stockFile
	months := []string{}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if entry.IsDir() {
			month := monthFolderNumber(name)
			if month == 0 {
				continue
			}
			inner, err := os.ReadDir(filepath.Join(folder, name))
			if err != nil {
				return nil, nil, err
			}
			months = append(months, name)
			for _, file := range inner {
				if file.Type().IsRegular() && !strings.HasPrefix(file.Name(), ".") {
					files = append(files, stockFile{name: file.Name(), path: name + "/" + file.Name(), month: month})
				}
			}
			continue
		}
		if entry.Type().IsRegular() {
			files = append(files, stockFile{name: name, path: name})
		}
	}
	return files, months, nil
}

// belongsIn reports whether a file dated date (YYYY-MM-DD) is in the right
// month folder, and the right year folder when the folder is named for one.
func belongsIn(date string, month, year int) bool {
	if year != 0 && date[:4] != fmt.Sprint(year) {
		return false
	}
	return month == 0 || date[5:7] == fmt.Sprintf("%02d", month)
}

// parseAttendanceName reads YYYY-MM-DD_HHMM_side.ext, with the earlier
// left/right sides, or the same name ending in .no-photo.txt.
func parseAttendanceName(name string) (date, side string, entry AttendanceEntry, ok bool) {
	stem, status := "", ""
	if noted, found := strings.CutSuffix(name, noPhotoNoteSuffix); found {
		stem, status = noted, "missing"
	} else if isPhotoExt(filepath.Ext(name)) {
		stem, status = strings.TrimSuffix(name, filepath.Ext(name)), "photo"
	} else {
		return "", "", AttendanceEntry{}, false
	}
	parts := strings.Split(stem, "_")
	if len(parts) != 3 || !validDate(parts[0]) || len(parts[1]) != 4 || !allDigits(parts[1]) {
		return "", "", AttendanceEntry{}, false
	}
	clock := parts[1][:2] + ":" + parts[1][2:]
	if _, err := time.Parse("15:04", clock); err != nil {
		return "", "", AttendanceEntry{}, false
	}
	switch parts[2] {
	case signInSide.name, signInSide.legacy:
		side = signInSide.name
	case signOutSide.name, signOutSide.legacy:
		side = signOutSide.name
	default:
		return "", "", AttendanceEntry{}, false
	}
	return parts[0], side, AttendanceEntry{Status: status, Time: clock, File: name}, true
}

// parseActivityName reads YYYY-MM-DD_HHMMSS_NNN.ext.
func parseActivityName(name string) (string, bool) {
	if ext := filepath.Ext(name); !isPhotoExt(ext) && !isVideoExt(ext) {
		return "", false
	}
	parts := strings.Split(strings.TrimSuffix(name, filepath.Ext(name)), "_")
	if len(parts) != 3 || !validDate(parts[0]) || len(parts[1]) != 6 || !allDigits(parts[1]) || !allDigits(parts[2]) {
		return "", false
	}
	return parts[0], true
}

func validDate(text string) bool {
	parsed, err := time.Parse("2006-01-02", text)
	return err == nil && parsed.Format("2006-01-02") == text
}

func isPhotoExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".png", ".gif":
		return true
	}
	return false
}
