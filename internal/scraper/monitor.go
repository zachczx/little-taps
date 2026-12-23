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
	finish       func(string)
	stop         chan struct{}
	done         chan struct{}
}

func newProgressMonitor(ctx context.Context, after time.Duration, notify, finish func(string)) *progressMonitor {
	monitor := &progressMonitor{
		lastProgress: time.Now(), after: after, notify: notify, finish: finish,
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

// StopAlert says that the run failed, and FinishAlert that it ended as it should.
// Only the first of them is delivered.
func (m *progressMonitor) StopAlert(message string) {
	m.endAlert(message, m.notify)
}

// Ended alerts that a run of what failed with err, unless it was cancelled.
func (m *progressMonitor) Ended(ctx context.Context, what string, err error) {
	if err != nil && ctx.Err() == nil {
		m.StopAlert(what + " stopped: " + err.Error())
	}
}

func (m *progressMonitor) FinishAlert(message string) {
	m.endAlert(message, m.finish)
}

func (m *progressMonitor) endAlert(message string, deliver func(string)) {
	m.mu.Lock()
	if m.stopAlerted {
		m.mu.Unlock()
		return
	}
	m.stopAlerted = true
	m.mu.Unlock()
	deliver(message)
}

func (m *progressMonitor) Close() {
	close(m.stop)
	<-m.done
}
