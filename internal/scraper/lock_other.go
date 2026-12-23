//go:build !windows

package scraper

import (
	"errors"
	"os"
	"syscall"
)

// mayBeInUse is always false: an open file can be replaced here.
func mayBeInUse(string, error) bool { return false }

// lockFile takes an exclusive advisory lock on path. The kernel releases it
// when the process exits, so a crash cannot leave a stale lock behind.
func lockFile(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errAlreadyLocked
		}
		return nil, err
	}
	return func() {
		_ = os.Remove(path)
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		_ = file.Close()
	}, nil
}
