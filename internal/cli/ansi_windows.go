package cli

import (
	"os"

	"golang.org/x/sys/windows"
)

// enableANSI makes a Windows console read ANSI colours, which older ones do
// only on request, and reports whether it does.
func enableANSI(file *os.File) bool {
	handle := windows.Handle(file.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return false
	}
	return windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil
}
