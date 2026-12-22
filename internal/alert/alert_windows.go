package alert

import (
	"runtime"
	"syscall"
	"unsafe"
)

var (
	user32      = syscall.NewLazyDLL("user32.dll")
	messageBeep = user32.NewProc("MessageBeep")
	messageBox  = user32.NewProc("MessageBoxW")
)

func playAlertSound() {
	// MB_ICONWARNING uses the user's configured Windows warning sound.
	messageBeep.Call(0x30)
}

// showMessageBox is the plain popup, for a Windows without task dialogs.
func showMessageBox(message string) {
	text, err := syscall.UTF16PtrFromString(message)
	if err != nil {
		return
	}
	title, err := syscall.UTF16PtrFromString(appName)
	if err != nil {
		return
	}
	// MB_OK | MB_ICONWARNING. The popup is shown only when explicitly selected.
	messageBox.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0x30)
	runtime.KeepAlive(text)
	runtime.KeepAlive(title)
}
