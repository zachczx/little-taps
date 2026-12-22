//go:build desktop || bindings

package desktop

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"little-taps/internal/scraper"
)

// thumbStore keeps the stocktake's thumbnails on disk, so each photo is shrunk
// once and not again after every start. The files are small copies of personal
// photos outside the save folder, so it writes nothing until it is turned on,
// clearing it deletes them all, and prune drops those whose photo is gone.
type thumbStore struct {
	mu  sync.RWMutex
	dir string
	on  bool
}

// thumbHeader is the first line of a stored thumbnail and says which version of
// which photo it shows. The JPEG follows it.
type thumbHeader struct {
	Path  string    `json:"path"`
	Mod   time.Time `json:"mod"`
	Size  int64     `json:"size"`
	Width int       `json:"width"`
}

// thumbStoreDir is in the local app data, since a copy that can be made again
// has no place in a roaming profile. A development build has its own, as it has
// its own settings.
func thumbStoreDir() (string, error) {
	name := strings.Replace(strings.TrimSuffix(settingsFile, ".json"), "settings", "thumbs", 1)
	if override := strings.TrimSpace(os.Getenv(scraper.AppDataDirEnv)); override != "" {
		return filepath.Join(override, name), nil
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "Little Taps", name), nil
}

// file is where key's thumbnail is stored. A changed photo keeps the name, so
// its new thumbnail replaces the old one.
func (s *thumbStore) file(key thumbKey) string {
	name, _ := json.Marshal(thumbHeader{Path: key.path, Width: key.width})
	sum := sha256.Sum256(name)
	return filepath.Join(s.dir, hex.EncodeToString(sum[:16])+".thumb")
}

func (s *thumbStore) get(key thumbKey) ([]byte, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.on {
		return nil, false
	}
	raw, err := os.ReadFile(s.file(key))
	if err != nil {
		return nil, false
	}
	line, data, found := bytes.Cut(raw, []byte("\n"))
	var header thumbHeader
	if !found || json.Unmarshal(line, &header) != nil || len(data) == 0 {
		return nil, false
	}
	current := header.Path == key.path && header.Mod.Equal(key.mod) && header.Size == key.size && header.Width == key.width
	return data, current
}

// put stores a thumbnail. One that cannot be stored is only made again later,
// so a failure is not reported.
func (s *thumbStore) put(key thumbKey, data []byte) {
	header, err := json.Marshal(thumbHeader{Path: key.path, Mod: key.mod, Size: key.size, Width: key.width})
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.on || os.MkdirAll(s.dir, 0o700) != nil {
		return
	}
	_ = replaceFile(s.file(key), append(append(header, '\n'), data...))
}

// turnOn lets the store keep thumbnails.
func (s *thumbStore) turnOn() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.on = true
}

// turnOff stops the store and deletes everything in it.
func (s *thumbStore) turnOff() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.on = false
	return os.RemoveAll(s.dir)
}

// prune deletes the thumbnails of photos that are gone or have changed since,
// and files that are not whole thumbnails.
func (s *thumbStore) prune() {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		s.pruneFile(filepath.Join(s.dir, entry.Name()))
	}
}

func (s *thumbStore) pruneFile(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.on && !thumbIsCurrent(path) {
		_ = os.Remove(path)
	}
}

func thumbIsCurrent(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	line, err := bufio.NewReader(file).ReadBytes('\n')
	file.Close()
	var header thumbHeader
	if err != nil || json.Unmarshal(line, &header) != nil {
		return false
	}
	info, err := os.Stat(header.Path)
	if err != nil {
		// A photo that cannot be reached for now may still be there.
		return !errors.Is(err, fs.ErrNotExist)
	}
	return info.ModTime().Equal(header.Mod) && info.Size() == header.Size
}

func (a *App) thumbnailStore() (*thumbStore, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stored == nil {
		dir, err := thumbStoreDir()
		if err != nil {
			return nil, err
		}
		a.stored = &thumbStore{dir: dir}
	}
	return a.stored, nil
}

// SetStocktakePhotos follows the setting that shows photos in the stocktake.
// While it is on their thumbnails are kept on disk, and turning it off deletes
// them.
func (a *App) SetStocktakePhotos(on bool) error {
	store, err := a.thumbnailStore()
	if err != nil {
		return err
	}
	if !on {
		return store.turnOff()
	}
	store.turnOn()
	go store.prune()
	return nil
}
