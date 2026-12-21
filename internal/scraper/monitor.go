package scraper

import (
	"context"
	"fmt"
	"sync"
	"time"
)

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
