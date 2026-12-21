// Package alert notifies the user by toast, sound, popup or terminal message.
package alert

import (
	"fmt"
	"os"
	"sync"
)

// Notifier delivers run alerts in one of the supported modes.
type Notifier struct {
	mode      string
	mu        sync.Mutex
	wg        sync.WaitGroup
	report    func(string)
	deliverFn func(mode, message string)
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

func deliverAlert(mode, message string) {
	switch mode {
	case "sound":
		playAlertSound()
	case "toast":
		showAlertToast(message)
	case "popup":
		ShowPopup(message)
	}
}

func (n *Notifier) Alert(message string) {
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
		deliver("sound", message)
	case "toast", "popup":
		n.wg.Add(1)
		go func(mode, msg string) {
			defer n.wg.Done()
			deliver(mode, msg)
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
