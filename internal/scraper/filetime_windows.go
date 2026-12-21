package scraper

import (
	"syscall"
	"time"
)

func setAllFileTimes(file string, stamp time.Time) error {
	filetime := syscall.NsecToFiletime(stamp.UnixNano())
	path, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	handle, err := syscall.CreateFile(
		path,
		syscall.FILE_WRITE_ATTRIBUTES,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(handle)
	return syscall.SetFileTime(handle, &filetime, &filetime, &filetime)
}
