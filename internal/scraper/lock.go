package scraper

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const outputLockName = ".small-app-scraper.lock"

var errAlreadyLocked = errors.New("already locked")

// acquireRunLocks stops two runs, from the CLI or the desktop app, from using
// the same output folder or the same device at once.
func acquireRunLocks(output, serial string) (func(), error) {
	if err := os.MkdirAll(output, 0o700); err != nil {
		return nil, err
	}
	releaseOutput, err := lockFile(filepath.Join(output, outputLockName))
	if errors.Is(err, errAlreadyLocked) {
		return nil, fmt.Errorf("another run is already using the output folder %s", output)
	}
	if err != nil {
		return nil, fmt.Errorf("lock output folder: %w", err)
	}
	root, err := AppDataDir()
	if err != nil {
		releaseOutput()
		return nil, err
	}
	locks := filepath.Join(root, "locks")
	if err := os.MkdirAll(locks, 0o700); err != nil {
		releaseOutput()
		return nil, err
	}
	releaseDevice, err := lockFile(filepath.Join(locks, "device-"+lockSafeName(serial)+".lock"))
	if errors.Is(err, errAlreadyLocked) {
		releaseOutput()
		return nil, fmt.Errorf("another run is already using device %s", serial)
	}
	if err != nil {
		releaseOutput()
		return nil, fmt.Errorf("lock device: %w", err)
	}
	return func() {
		releaseDevice()
		releaseOutput()
	}, nil
}

func lockSafeName(serial string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' {
			return r
		}
		return '_'
	}, serial)
}

// removeStagedDownloads deletes partial downloads and date-writing temporary
// files left by a run that was killed between pulling a photo and saving it,
// in output and its month folders, 01 to 12. Call it only while holding
// the output folder lock, so another run's staged files are never touched.
func removeStagedDownloads(output string) (int, error) {
	entries, err := os.ReadDir(output)
	if err != nil {
		return 0, err
	}
	removed := 0
	var failures []error
	for _, entry := range entries {
		if entry.IsDir() && monthFolderNumber(entry.Name()) != 0 {
			count, err := removeStagedIn(filepath.Join(output, entry.Name()))
			removed += count
			if err != nil {
				failures = append(failures, err)
			}
		}
	}
	count, err := removeStagedIn(output)
	return removed + count, errors.Join(append(failures, err)...)
}

// removeStagedIn deletes the staged and temporary files in one folder.
func removeStagedIn(output string) (int, error) {
	entries, err := os.ReadDir(output)
	if err != nil {
		return 0, err
	}
	removed := 0
	var failures []error
	for _, entry := range entries {
		name := entry.Name()
		staged := strings.HasPrefix(name, ".download-") && strings.Contains(name, ".part")
		dating := strings.HasPrefix(name, ".exif-") && strings.HasSuffix(name, ".tmp")
		if entry.IsDir() || !staged && !dating {
			continue
		}
		if err := os.Remove(filepath.Join(output, name)); err != nil {
			failures = append(failures, err)
			continue
		}
		removed++
	}
	return removed, errors.Join(failures...)
}
