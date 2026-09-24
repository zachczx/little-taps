package main

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	gridDateID = "com.taidii.diibear.busybees:id/tv_Date"
	dropOffID  = "com.taidii.diibear.busybees:id/tv_drop_off_time"
	pickUpID   = "com.taidii.diibear.busybees:id/tv_pick_up_time"
)

type coordinate struct{ x, y int }

type attendanceCoordinates struct {
	left, right, download, close, previous coordinate
}

func attendanceProfile(name string) (attendanceCoordinates, error) {
	switch name {
	case "emulator":
		return attendanceCoordinates{
			left: coordinate{353, 1264}, right: coordinate{1011, 1234},
			download: coordinate{1257, 2798}, close: coordinate{115, 247}, previous: coordinate{103, 526},
		}, nil
	case "pixel8":
		return attendanceCoordinates{
			left: coordinate{353, 1080}, right: coordinate{998, 1122},
			download: coordinate{1224, 2834}, close: coordinate{108, 89}, previous: coordinate{128, 465},
		}, nil
	default:
		return attendanceCoordinates{}, fmt.Errorf("unknown attendance profile %q", name)
	}
}

type uiNode struct {
	ResourceID string   `xml:"resource-id,attr"`
	Text       string   `xml:"text,attr"`
	Children   []uiNode `xml:"node"`
}

type uiHierarchy struct {
	Nodes []uiNode `xml:"node"`
}

type gridDetails struct {
	date, dropOff, pickUp string
	visible               bool
}

func parseGrid(data []byte) (gridDetails, error) {
	var root uiHierarchy
	if err := xml.Unmarshal(data, &root); err != nil {
		return gridDetails{}, fmt.Errorf("parse Android UI XML: %w", err)
	}
	var details gridDetails
	var visit func(uiNode)
	visit = func(node uiNode) {
		switch node.ResourceID {
		case gridDateID:
			details.visible = true
			details.date = node.Text
		case dropOffID:
			details.dropOff = node.Text
		case pickUpID:
			details.pickUp = node.Text
		}
		for _, child := range node.Children {
			visit(child)
		}
	}
	for _, node := range root.Nodes {
		visit(node)
	}
	return details, nil
}

func readGrid(ctx context.Context, adb *adbClient) (gridDetails, error) {
	data, err := adb.dumpUI(ctx)
	if err != nil {
		return gridDetails{}, err
	}
	return parseGrid(data)
}

func ensureGrid(ctx context.Context, adb *adbClient, coords attendanceCoordinates) error {
	for attempt := 0; attempt < 3; attempt++ {
		details, err := readGrid(ctx, adb)
		if err == nil && details.visible {
			return nil
		}
		if err := sleep(ctx, time.Second); err != nil {
			return err
		}
	}
	if err := adb.tap(ctx, coords.close); err != nil {
		return err
	}
	if err := sleep(ctx, 1500*time.Millisecond); err != nil {
		return err
	}
	if details, err := readGrid(ctx, adb); err == nil && details.visible {
		return nil
	}
	if err := adb.back(ctx); err != nil {
		return err
	}
	if err := sleep(ctx, 1500*time.Millisecond); err != nil {
		return err
	}
	if details, err := readGrid(ctx, adb); err == nil && details.visible {
		return nil
	}
	return errors.New("could not return to attendance grid; check the app screen")
}

func runAttendance(ctx context.Context, adb *adbClient, coords attendanceCoordinates, output string, maxPages, downloadAttempts int, until time.Time, notify *notifier, stallAfter time.Duration) (runErr error) {
	monitor := newProgressMonitor(ctx, stallAfter, notify.Alert)
	defer monitor.Close()
	defer func() {
		if runErr != nil && ctx.Err() == nil {
			monitor.StopAlert("Attendance stopped: " + runErr.Error())
		}
	}()
	if err := os.MkdirAll(output, 0o700); err != nil {
		return err
	}
	if err := ensureGrid(ctx, adb, coords); err != nil {
		return err
	}
	var previousDate string
	for page := 0; page < maxPages; page++ {
		details, err := readGrid(ctx, adb)
		if err != nil {
			return err
		}
		if !details.visible {
			return errors.New("attendance grid disappeared")
		}
		date, err := parseAttendanceDate(details.date)
		if err != nil {
			return err
		}
		dateKey := date.Format("2006-01-02")
		if dateKey == previousDate {
			return fmt.Errorf("attendance date stayed at %s after Previous; stopped to avoid repeating it", dateKey)
		}
		if !until.IsZero() && date.Before(until) {
			fmt.Printf("Reached %s, before requested end date %s.\n", dateKey, until.Format("2006-01-02"))
			monitor.StopAlert("Attendance reached the requested end date.")
			return nil
		}
		fmt.Printf("Attendance %s: drop-off %q, pick-up %q\n", dateKey, details.dropOff, details.pickUp)
		adb.emit(runEvent{Kind: "progress", Message: "Reading attendance " + dateKey, Current: dateKey})
		for _, photo := range []struct {
			name  string
			clock string
			point coordinate
		}{{"left", details.dropOff, coords.left}, {"right", details.pickUp, coords.right}} {
			stamp, present, err := attendanceTimestamp(date, photo.clock)
			if err != nil {
				return err
			}
			if !present {
				continue
			}
			if err := downloadAttendancePhoto(ctx, adb, coords, output, dateKey, photo.name, photo.point, stamp, downloadAttempts); err != nil {
				return err
			}
			monitor.Progress()
		}
		monitor.Progress()
		if !until.IsZero() && (date.Equal(until) || date.Before(until)) {
			monitor.StopAlert("Attendance reached the requested end date.")
			return nil
		}
		if page+1 == maxPages {
			fmt.Printf("Stopped at --max-pages=%d.\n", maxPages)
			monitor.StopAlert(fmt.Sprintf("Attendance stopped at the %d-page limit.", maxPages))
			return nil
		}
		previousDate = dateKey
		if err := ensureGrid(ctx, adb, coords); err != nil {
			return err
		}
		if err := adb.tap(ctx, coords.previous); err != nil {
			return err
		}
		if err := waitForNextDate(ctx, adb, previousDate); err != nil {
			return err
		}
	}
	return nil
}

func waitForNextDate(ctx context.Context, adb *adbClient, previous string) error {
	for attempt := 0; attempt < 6; attempt++ {
		if err := sleep(ctx, time.Second); err != nil {
			return err
		}
		details, err := readGrid(ctx, adb)
		if err == nil && details.visible {
			if date, dateErr := parseAttendanceDate(details.date); dateErr == nil && date.Format("2006-01-02") != previous {
				return nil
			}
		}
	}
	return fmt.Errorf("attendance date did not change after Previous from %s; check the app screen", previous)
}

func downloadAttendancePhoto(ctx context.Context, adb *adbClient, coords attendanceCoordinates, output, dateKey, side string, point coordinate, stamp time.Time, downloadAttempts int) error {
	base := dateKey + "_" + stamp.Format("1504") + "_" + side
	if matches, err := filepath.Glob(filepath.Join(output, base+".*")); err == nil && len(matches) > 0 {
		fmt.Printf("  %s: already saved; skipping\n", side)
		adb.emit(runEvent{Kind: "progress", Message: side + " photo already saved; skipping", Current: dateKey})
		return nil
	}
	if err := adb.tap(ctx, point); err != nil {
		return err
	}
	if err := sleep(ctx, 1500*time.Millisecond); err != nil {
		return err
	}
	workErr := func() error {
		name, err := adb.downloadPicture(ctx, coords.download, downloadAttempts, 8*time.Second)
		if err != nil {
			return err
		}
		staged, _, err := stagePhoto(ctx, adb, output, name)
		if err != nil {
			return err
		}
		defer os.Remove(staged)
		final := filepath.Join(output, base+strings.ToLower(filepath.Ext(name)))
		if err := finalizePhoto(ctx, staged, final, stamp); err != nil {
			return err
		}
		fmt.Printf("  %s: saved %s\n", side, final)
		adb.emit(runEvent{Kind: "saved", Message: "Saved " + side + " attendance photo", Current: dateKey, File: final})
		return nil
	}()
	closeErr := adb.tap(ctx, coords.close)
	if closeErr == nil {
		closeErr = ensureGrid(ctx, adb, coords)
	}
	return errors.Join(workErr, closeErr)
}
