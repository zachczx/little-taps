package main

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"
)

type notifier struct {
	mode      string
	mu        sync.Mutex
	wg        sync.WaitGroup
	report    func(string)
	deliverFn func(mode, message string)
}

func validateAlertMode(mode string) error {
	switch mode {
	case "toast", "sound", "popup", "terminal", "off":
		return nil
	default:
		return fmt.Errorf("invalid --alert %q: use toast, sound, popup, terminal, or off", mode)
	}
}

func newNotifier(mode string) (*notifier, error) {
	if err := validateAlertMode(mode); err != nil {
		return nil, err
	}
	return &notifier{mode: mode}, nil
}

func deliverAlert(mode, message string) {
	switch mode {
	case "sound":
		playAlertSound()
	case "toast":
		showAlertToast(message)
	case "popup":
		showAlertPopup(message)
	}
}

func (n *notifier) Alert(message string) {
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

func (n *notifier) Wait() {
	n.wg.Wait()
}

type progressMonitor struct {
	mu           sync.Mutex
	lastProgress time.Time
	stallAlerted bool
	stopAlerted  bool
	after        time.Duration
	notify       func(string)
	stop         chan struct{}
	done         chan struct{}
}

func newProgressMonitor(ctx context.Context, after time.Duration, notify func(string)) *progressMonitor {
	monitor := &progressMonitor{
		lastProgress: time.Now(), after: after, notify: notify,
		stop: make(chan struct{}), done: make(chan struct{}),
	}
	if after == 0 {
		close(monitor.done)
		return monitor
	}
	interval := after / 4
	if interval > 5*time.Second {
		interval = 5 * time.Second
	}
	if interval < 100*time.Millisecond {
		interval = 100 * time.Millisecond
	}
	go func() {
		defer close(monitor.done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-monitor.stop:
				return
			case now := <-ticker.C:
				monitor.check(now)
			}
		}
	}()
	return monitor
}

func (m *progressMonitor) Progress() {
	m.mu.Lock()
	m.lastProgress = time.Now()
	m.stallAlerted = false
	m.mu.Unlock()
}

func (m *progressMonitor) check(now time.Time) {
	m.mu.Lock()
	if m.stallAlerted || now.Sub(m.lastProgress) < m.after {
		m.mu.Unlock()
		return
	}
	m.stallAlerted = true
	m.mu.Unlock()
	m.notify(fmt.Sprintf("No scraper progress for %s; check the emulator.", m.after))
}

func (m *progressMonitor) StopAlert(message string) {
	m.mu.Lock()
	if m.stopAlerted {
		m.mu.Unlock()
		return
	}
	m.stopAlerted = true
	m.mu.Unlock()
	m.notify(message)
}

func (m *progressMonitor) Close() {
	close(m.stop)
	<-m.done
}
