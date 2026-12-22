//go:build desktop

package desktop

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"little-taps/internal/scraper"
)

func storedThumbs(t *testing.T, dir string) int {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	return len(files)
}

func TestStocktakeThumbnailsAreStoredOnlyWhileTurnedOn(t *testing.T) {
	data, folder := t.TempDir(), t.TempDir()
	t.Setenv(scraper.AppDataDirEnv, data)
	dir := filepath.Join(data, "thumbs")
	writeJPEG(t, filepath.Join(folder, "a.jpg"), 400, 300)
	app := &App{}
	request := func(extra string) {
		t.Helper()
		target := "/thumb?w=100&path=a.jpg&folder=" + url.QueryEscape(folder) + extra
		recorder := httptest.NewRecorder()
		app.photoHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
		if recorder.Code != http.StatusOK || recorder.Body.Len() == 0 {
			t.Fatalf("got %d: %s", recorder.Code, recorder.Body)
		}
		if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("the window must not keep its own copy, got Cache-Control %q", got)
		}
	}
	request("&keep=1")
	if n := storedThumbs(t, dir); n != 0 {
		t.Fatalf("stored %d thumbnails before it was turned on", n)
	}
	if err := app.SetStocktakePhotos(true); err != nil {
		t.Fatal(err)
	}
	request("")
	if n := storedThumbs(t, dir); n != 0 {
		t.Fatalf("stored %d thumbnails that are not the stocktake's", n)
	}
	// It is in memory by now, and still has to reach the disk.
	request("&keep=1")
	if n := storedThumbs(t, dir); n != 1 {
		t.Fatalf("stored %d thumbnails, want 1", n)
	}
	if err := app.SetStocktakePhotos(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("turning it off must delete the thumbnails, got %v", err)
	}
	request("&keep=1")
	if n := storedThumbs(t, dir); n != 0 {
		t.Fatalf("stored %d thumbnails after it was turned off", n)
	}
}

func TestStoredThumbnailOutlivesTheAppUntilItsPhotoChanges(t *testing.T) {
	folder := t.TempDir()
	photo := filepath.Join(folder, "a.jpg")
	writeJPEG(t, photo, 400, 300)
	store := &thumbStore{dir: filepath.Join(t.TempDir(), "thumbs"), on: true}
	first, err := newThumbCache(4).thumbnail(t.Context(), photo, 100, store)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(photo)
	if err != nil {
		t.Fatal(err)
	}
	key := thumbKey{path: photo, mod: info.ModTime(), size: info.Size(), width: 100}
	got, ok := store.get(key)
	if !ok || string(got) != string(first) {
		t.Fatal("a new start should find the stored thumbnail")
	}
	// A new cache with every decoder taken can only answer from the store.
	cache := newThumbCache(4)
	for range cap(cache.decode) {
		cache.decode <- struct{}{}
	}
	if _, err := cache.thumbnail(t.Context(), photo, 100, store); err != nil {
		t.Fatal(err)
	}
	later := info.ModTime().Add(time.Hour)
	if err := os.Chtimes(photo, later, later); err != nil {
		t.Fatal(err)
	}
	key.mod = later
	if _, ok := store.get(key); ok {
		t.Fatal("a changed photo needs a new thumbnail")
	}
	if _, err := newThumbCache(4).thumbnail(t.Context(), photo, 100, store); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.get(key); !ok || storedThumbs(t, store.dir) != 1 {
		t.Fatal("the new thumbnail should replace the old one")
	}
}

func TestPruneDropsThumbnailsWithoutTheirPhoto(t *testing.T) {
	folder := t.TempDir()
	store := &thumbStore{dir: filepath.Join(t.TempDir(), "thumbs"), on: true}
	for _, name := range []string{"kept.jpg", "deleted.jpg", "changed.jpg"} {
		photo := filepath.Join(folder, name)
		writeJPEG(t, photo, 400, 300)
		if _, err := newThumbCache(4).thumbnail(t.Context(), photo, 100, store); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(store.dir, "half.thumb"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(folder, "deleted.jpg")); err != nil {
		t.Fatal(err)
	}
	writeJPEG(t, filepath.Join(folder, "changed.jpg"), 500, 300)
	store.prune()
	if n := storedThumbs(t, store.dir); n != 1 {
		t.Fatalf("%d files left, want only the unchanged photo's", n)
	}
	info, err := os.Stat(filepath.Join(folder, "kept.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.get(thumbKey{path: filepath.Join(folder, "kept.jpg"), mod: info.ModTime(), size: info.Size(), width: 100}); !ok {
		t.Fatal("the unchanged photo's thumbnail should stay")
	}
}
