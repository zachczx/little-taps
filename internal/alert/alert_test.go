package alert

import (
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
	notify.deliverFn = func(mode, message string) {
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
