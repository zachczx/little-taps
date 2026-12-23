// Package alert notifies the user by toast, sound, popup or terminal message.
package alert

import (
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Notifier delivers run alerts in one of the supported modes.
type Notifier struct {
	mode      string
	mu        sync.Mutex
	wg        sync.WaitGroup
	report    func(string)
	photo     string
	deliverFn func(mode, message, photo string)
}

// ValidateMode reports whether mode is a supported alert mode.
func ValidateMode(mode string) error {
	switch mode {
	case "toast", "sound", "popup", "terminal", "off":
		return nil
	default:
		return fmt.Errorf("invalid --alert %q: use toast, sound, popup, terminal, or off", mode)
	}
}

// New returns a notifier for a validated alert mode.
func New(mode string) (*Notifier, error) {
	if err := ValidateMode(mode); err != nil {
		return nil, err
	}
	return &Notifier{mode: mode}, nil
}

func deliverAlert(mode, message, photo string) {
	switch mode {
	case "sound":
		playAlertSound()
	case "toast":
		showAlertToast(message, toastPhoto(photo))
	case "popup":
		ShowPopup(message)
	}
}

// SetPhoto gives the notifier a photo the run saved, for the toast that says it
// finished. The first one is kept, which is of the newest day.
func (n *Notifier) SetPhoto(path string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.photo == "" {
		n.photo = path
	}
}

// Finish alerts that a run ended as it should, with its photo if it has one.
func (n *Notifier) Finish(message string) {
	n.mu.Lock()
	photo := n.photo
	n.mu.Unlock()
	n.send(message, photo)
}

// Alert delivers a message that is not a finished run's, without a photo.
func (n *Notifier) Alert(message string) {
	n.send(message, "")
}

func (n *Notifier) send(message, photo string) {
	if n.mode == "off" {
		return
	}
	n.mu.Lock()
	if n.report != nil {
		n.report(message)
	} else {
		fmt.Fprintln(os.Stderr, "\nALERT:", message)
	}
	deliver := n.deliverFn
	n.mu.Unlock()
	if deliver == nil {
		deliver = deliverAlert
	}
	switch n.mode {
	case "sound":
		deliver("sound", message, "")
	case "toast", "popup":
		n.wg.Add(1)
		go func(mode, msg string) {
			defer n.wg.Done()
			deliver(mode, msg, photo)
		}(n.mode, message)
	}
}

func (n *Notifier) Wait() {
	n.wg.Wait()
}

// SetReport sends alert messages to report instead of standard error.
func (n *Notifier) SetReport(report func(string)) {
	n.mu.Lock()
	n.report = report
	n.mu.Unlock()
}

// toastPhoto is the full path of a picture Windows can show in a toast, or empty
// when the file is gone, cannot be read or is of another kind.
func toastPhoto(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png":
	default:
		return ""
	}
	full, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	file, err := os.Open(full)
	if err != nil {
		return ""
	}
	defer file.Close()
	if _, _, err := image.DecodeConfig(file); err != nil {
		return ""
	}
	return full
}
