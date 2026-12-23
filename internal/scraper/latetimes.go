package scraper

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// latestPostHour is the hour, in Singapore, after which a post's photos are
// dated as if posted at that hour. Teachers often post in the evening, and
// the photos were taken during the school day.
const latestPostHour = 17

// lateCutoff is the latest time on stamp's day that a post's photos start at.
func lateCutoff(stamp time.Time) time.Time {
	return time.Date(stamp.Year(), stamp.Month(), stamp.Day(), latestPostHour, 0, 0, 0, stamp.Location())
}

// postPhoto is an activity photo as its filename describes it: the time its
// post was made, which post at that minute it came from, and its place in it. The
// picture of a post itself comes before its photos, at -1.
type postPhoto struct {
	name           string
	posted         time.Time
	ordinal, index int
}

// parsePostPhoto reads an activity photo's filename, YYYY-MM-DD_HHMMSS_NNN,
// as feedPhotoName writes it, or a post picture's, as feedShotName does.
func parsePostPhoto(file string) (postPhoto, bool, error) {
	name := filepath.Base(file)
	parts := strings.Split(strings.TrimSuffix(name, filepath.Ext(name)), "_")
	if len(parts) != 3 || len(parts[1]) != 6 || !allDigits(parts[1]) {
		return postPhoto{}, false, nil
	}
	stamp, ok, err := retimeTarget(name)
	if err != nil || !ok {
		return postPhoto{}, false, err
	}
	if ordinal, shot := parseShotPart(parts[2]); shot {
		return postPhoto{name: name, posted: stamp, ordinal: ordinal, index: -1}, true, nil
	}
	sequence, err := strconv.Atoi(parts[2])
	if err != nil {
		return postPhoto{}, false, nil
	}
	index := sequence % 1000
	return postPhoto{name: name, posted: stamp.Add(-time.Duration(index) * time.Second), ordinal: sequence / 1000, index: index}, true, nil
}

// lateStamps dates the photos in files that were posted after the cutoff, by
// filename. Each day's late photos run on from the cutoff one second apart, in
// the order they were posted, so two late posts do not mix. Photos posted by
// the cutoff are left out: they keep the time in their filename.
func lateStamps(files []string) (map[string]time.Time, error) {
	var photos []postPhoto
	for _, file := range files {
		photo, ok, err := parsePostPhoto(file)
		if err != nil {
			return nil, err
		}
		if ok {
			photos = append(photos, photo)
		}
	}
	slices.SortFunc(photos, func(a, b postPhoto) int {
		return cmp.Or(a.posted.Compare(b.posted), cmp.Compare(a.ordinal, b.ordinal), cmp.Compare(a.index, b.index), cmp.Compare(a.name, b.name))
	})
	stamps := map[string]time.Time{}
	next := map[string]time.Time{}
	for _, photo := range photos {
		day := photo.posted.Format("2006-01-02")
		free, ok := next[day]
		if !ok {
			free = lateCutoff(photo.posted)
		}
		if !photo.posted.After(lateCutoff(photo.posted)) {
			// A long post just before the cutoff can run past it.
			if end := photo.posted.Add(time.Duration(photo.index+1) * time.Second); end.After(free) {
				next[day] = end
			}
			continue
		}
		if _, ok := stamps[photo.name]; ok {
			continue // The same photo in the save folder and its month folder.
		}
		stamps[photo.name] = free
		next[day] = free
		if photo.index >= 0 { // A post's picture shares the time of its first photo.
			next[day] = free.Add(time.Second)
		}
	}
	return stamps, nil
}

// filesIn lists the files directly in dirs. A folder that does not exist has
// none.
func filesIn(dirs ...string) ([]string, error) {
	var files []string
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.Type().IsRegular() {
				files = append(files, filepath.Join(dir, entry.Name()))
			}
		}
	}
	return files, nil
}

// orderLatePhotos is spaceLatePhotos with a failure only warned about.
func (r *feedRun) orderLatePhotos(date time.Time) {
	if err := spaceLatePhotos(r.layout, r.undated, date, r.postsOnly); err != nil {
		r.adb.emit(Event{Kind: "warning", Message: fmt.Sprintf("Could not put the photos posted after %d:00 on %s in order: %v", latestPostHour, date.Format("2006-01-02"), err)})
	}
}

// spaceLatePhotos dates the late photos saved for a day again where another
// post saved since changes their place. The feed runs newest first, so a later
// post is saved, from the cutoff on, before the one its photos should follow. A
// run that saves only post pictures dates only those, and changes no photo.
func spaceLatePhotos(layout saveLayout, undated *undatedPhotos, date time.Time, postsOnly bool) error {
	files, err := filesIn(layout.lookIn(date)...)
	if err != nil {
		return err
	}
	day := date.Format("2006-01-02") + "_"
	files = slices.DeleteFunc(files, func(file string) bool { return !strings.HasPrefix(filepath.Base(file), day) })
	stamps, err := lateStamps(files)
	if err != nil {
		return err
	}
	var errs []error
	for _, file := range files {
		stamp, ok := stamps[filepath.Base(file)]
		if !ok {
			continue
		}
		if _, shot := parseShotName(filepath.Base(file)); postsOnly && !shot {
			continue
		}
		info, err := os.Stat(file)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if info.ModTime().Equal(stamp) {
			continue
		}
		exif, err := stampPhoto(file, stamp)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !exif {
			undated.set(file, stamp)
		}
	}
	return errors.Join(errs...)
}
