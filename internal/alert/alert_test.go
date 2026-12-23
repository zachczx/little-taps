package alert

import (
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestNotifierPopupDoesNotBlockCaller(t *testing.T) {
	notify, err := New("popup")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	notify.deliverFn = func(mode, message, _ string) {
		if mode != "popup" {
			t.Errorf("unexpected mode %q", mode)
		}
		close(started)
		<-release
	}
	var reported []string
	notify.report = func(message string) { reported = append(reported, message) }

	done := make(chan struct{})
	go func() {
		notify.Alert("run stopped")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("popup alert blocked caller")
	}
	<-started
	close(release)
	notify.Wait()
	if len(reported) != 1 || reported[0] != "run stopped" {
		t.Fatalf("unexpected reported alerts: %+v", reported)
	}
}

func TestNotifierShowsAPhotoOnlyWhenFinished(t *testing.T) {
	notify, err := New("toast")
	if err != nil {
		t.Fatal(err)
	}
	photos := map[string]string{}
	var mu sync.Mutex
	notify.deliverFn = func(_, message, photo string) {
		mu.Lock()
		defer mu.Unlock()
		photos[message] = photo
	}
	notify.report = func(string) {}
	notify.SetPhoto("newest.jpg")
	notify.SetPhoto("older.jpg")
	notify.Alert("stalled")
	notify.Finish("finished")
	notify.Wait()
	if photos["stalled"] != "" || photos["finished"] != "newest.jpg" {
		t.Fatalf("wrong photos: %v", photos)
	}
}

func TestToastPhotoLeavesOutWhatWindowsCannotShow(t *testing.T) {
	folder := t.TempDir()
	good := filepath.Join(folder, "good.JPG")
	file, err := os.Create(good)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(file, image.NewGray(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(folder, "broken.jpg")
	other := filepath.Join(folder, "photo.webp")
	for _, path := range []string{broken, other} {
		if err := os.WriteFile(path, []byte("not a picture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := toastPhoto(good); got != good {
		t.Errorf("a good photo was left out: %q", got)
	}
	for _, path := range []string{"", broken, other, folder, filepath.Join(folder, "gone.jpg")} {
		if got := toastPhoto(path); got != "" {
			t.Errorf("%q was kept as %q", path, got)
		}
	}
}
