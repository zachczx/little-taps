package scraper

import (
	"errors"
	"os"
	"syscall"
)

// lockFile holds path open without sharing, so a second process cannot open
// it. Windows releases the handle, and deletes the file, when the process
// exits, so a crash cannot leave a stale lock behind.
func lockFile(path string) (func(), error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	const (
		deleteAccess          = 0x00010000
		fileFlagDeleteOnClose = 0x04000000
		errorSharingViolation = syscall.Errno(32)
	)
	handle, err := syscall.CreateFile(
		name,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE|deleteAccess,
		0,
		nil,
		syscall.OPEN_ALWAYS,
		syscall.FILE_ATTRIBUTE_HIDDEN|fileFlagDeleteOnClose,
		0,
	)
	if errors.Is(err, errorSharingViolation) {
		return nil, errAlreadyLocked
	}
	// A lock file whose holder is closing is pending deletion and reports
	// access denied; a missing file with access denied is a permissions problem.
	if errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		if _, statErr := os.Stat(path); statErr == nil {
			return nil, errAlreadyLocked
		}
	}
	if err != nil {
		return nil, err
	}
	return func() { _ = syscall.CloseHandle(handle) }, nil
}
