//go:build desktop || bindings

package desktop

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"little-taps/internal/scraper"
)

// The photos runs saved that the owner has not looked at yet, as filenames under
// each save folder. The window decides what counts as looked at; this only keeps
// the list between starts.

// unseenPath is beside the settings. A development build has its own list, as it
// has its own settings.
func unseenPath() (string, error) {
	dir, err := scraper.AppDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, strings.Replace(settingsFile, "settings", "unseen-photos", 1)), nil
}

// readUnseen returns an empty list when there is none or it is damaged, since it
// only marks photos that are safe in their folder.
func readUnseen(path string) (map[string][]string, error) {
	unseen := map[string][]string{}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return unseen, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(data, &unseen) != nil || unseen == nil {
		return map[string][]string{}, nil
	}
	return unseen, nil
}

// UnseenPhotos returns the filenames not looked at yet, by save folder.
func (a *App) UnseenPhotos() (map[string][]string, error) {
	path, err := unseenPath()
	if err != nil {
		return nil, err
	}
	a.unseenMu.Lock()
	defer a.unseenMu.Unlock()
	return readUnseen(path)
}

// SetUnseenPhotos replaces the filenames not looked at yet in one save folder and
// leaves the other folders as they are.
func (a *App) SetUnseenPhotos(folder string, names []string) error {
	if strings.TrimSpace(folder) == "" {
		return errors.New("no save folder given")
	}
	path, err := unseenPath()
	if err != nil {
		return err
	}
	a.unseenMu.Lock()
	defer a.unseenMu.Unlock()
	unseen, err := readUnseen(path)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		delete(unseen, folder)
	} else {
		unseen[folder] = names
	}
	data, err := json.Marshal(unseen)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return replaceFile(path, data)
}
