package scraper

import (
	"fmt"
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

// ActivityDay counts the activity photos a folder holds for one date.
type ActivityDay struct {
	Date   string `json:"date"`
	Photos int    `json:"photos"`
}

// Stocktake lists what a save folder already holds, read from filenames.
type Stocktake struct {
	Mode       Mode            `json:"mode"`
	Folder     string          `json:"folder"`
	Attendance []AttendanceDay `json:"attendance"`
	Activity   []ActivityDay   `json:"activity"`
	// Other counts files whose names the scraper did not write.
	Other int `json:"other"`
}

// TakeStock reads a save folder and reports, by date, the photos and
// no-photo notes the scraper wrote there. Dates are sorted oldest first.
func TakeStock(folder string, mode Mode) (Stocktake, error) {
	result := Stocktake{Mode: mode, Folder: folder, Attendance: []AttendanceDay{}, Activity: []ActivityDay{}}
	switch mode {
	case ActivityMode, AttendanceMode:
	default:
		return result, fmt.Errorf("unsupported scrape mode %q", mode)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return result, err
	}
	attendance := map[string]*AttendanceDay{}
	activity := map[string]int{}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || strings.HasPrefix(name, ".") {
			continue
		}
		switch mode {
		case AttendanceMode:
			date, side, entryInfo, ok := parseAttendanceName(name)
			if !ok {
				result.Other++
				continue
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
		case ActivityMode:
			date, ok := parseActivityName(name)
			if !ok {
				result.Other++
				continue
			}
			activity[date]++
		}
	}
	for _, day := range attendance {
		result.Attendance = append(result.Attendance, *day)
	}
	sort.Slice(result.Attendance, func(i, j int) bool { return result.Attendance[i].Date < result.Attendance[j].Date })
	for date, photos := range activity {
		result.Activity = append(result.Activity, ActivityDay{Date: date, Photos: photos})
	}
	sort.Slice(result.Activity, func(i, j int) bool { return result.Activity[i].Date < result.Activity[j].Date })
	return result, nil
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
	if !isPhotoExt(filepath.Ext(name)) {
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
