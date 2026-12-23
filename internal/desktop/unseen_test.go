//go:build desktop

package desktop

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"little-taps/internal/scraper"
)

func TestUnseenPhotosAreKeptForEachFolder(t *testing.T) {
	t.Setenv(scraper.AppDataDirEnv, filepath.Join(t.TempDir(), "new"))
	check := func(want map[string][]string) {
		t.Helper()
		// A new App reads what an earlier one left.
		got, err := (&App{}).UnseenPhotos()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, %v; want %v", got, err, want)
		}
	}
	set := func(folder string, names ...string) {
		t.Helper()
		if err := (&App{}).SetUnseenPhotos(folder, names); err != nil {
			t.Fatal(err)
		}
	}
	check(map[string][]string{})
	set(`d:\activity`, "a.jpg", "b.jpg")
	set(`d:\attendance`, "c.jpg")
	check(map[string][]string{`d:\activity`: {"a.jpg", "b.jpg"}, `d:\attendance`: {"c.jpg"}})
	set(`d:\activity`, "b.jpg")
	set(`d:\attendance`)
	check(map[string][]string{`d:\activity`: {"b.jpg"}})
	if err := (&App{}).SetUnseenPhotos(" ", []string{"a.jpg"}); err == nil {
		t.Fatal("a list needs a folder")
	}
}

func TestDamagedUnseenPhotosStartAgain(t *testing.T) {
	t.Setenv(scraper.AppDataDirEnv, t.TempDir())
	path, err := unseenPath()
	if err != nil {
		t.Fatal(err)
	}
	for _, damaged := range []string{"{", "null", `{"d:\\a": 3}`} {
		if err := os.WriteFile(path, []byte(damaged), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := (&App{}).UnseenPhotos(); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("%s: got %v, %v; want an empty list", damaged, got, err)
		}
		if err := (&App{}).SetUnseenPhotos(`d:\a`, []string{"a.jpg"}); err != nil {
			t.Fatal(err)
		}
	}
}
