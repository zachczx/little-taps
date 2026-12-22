package alert

import (
	"errors"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procCreateActCtx     = kernel32.NewProc("CreateActCtxW")
	procActivateActCtx   = kernel32.NewProc("ActivateActCtx")
	procDeactivateActCtx = kernel32.NewProc("DeactivateActCtx")
	procReleaseActCtx    = kernel32.NewProc("ReleaseActCtx")

	errNoTaskDialog = errors.New("task dialogs are not available")
)

const (
	actCtxResourceNameValid = 0x8 // ACTCTX_FLAG_RESOURCE_NAME_VALID
	shell32ManifestID       = 124
)

type actCtx struct {
	size                  uint32
	flags                 uint32
	source                *uint16
	processorArchitecture uint16
	langID                uint16
	assemblyDirectory     *uint16
	resourceName          uintptr
	applicationName       *uint16
	module                windows.Handle
}

// ShowPopup shows message in a blocking dialog where the platform supports
// one.
func ShowPopup(message string) {
	if showTaskDialog(message) != nil {
		showMessageBox(message)
	}
}

// showTaskDialog shows message in a Windows task dialog. Task dialogs are only
// in version 6 of the common controls. The desktop app's manifest asks for
// that version; the CLI has no manifest, so the dialog is opened under the one
// inside shell32.dll, which asks for it too.
func showTaskDialog(message string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	source, err := windows.UTF16PtrFromString(filepath.Join(system, "shell32.dll"))
	if err != nil {
		return err
	}
	request := actCtx{flags: actCtxResourceNameValid, source: source, resourceName: shell32ManifestID}
	request.size = uint32(unsafe.Sizeof(request))
	context, _, err := procCreateActCtx.Call(uintptr(unsafe.Pointer(&request)))
	if windows.Handle(context) == windows.InvalidHandle {
		return err
	}
	defer procReleaseActCtx.Call(context)
	var cookie uintptr
	if ok, _, err := procActivateActCtx.Call(context, uintptr(unsafe.Pointer(&cookie))); ok == 0 {
		return err
	}
	defer procDeactivateActCtx.Call(0, cookie)

	// Loaded by name under the context above, so Windows picks version 6.
	library, err := windows.LoadLibrary("comctl32.dll")
	if err != nil {
		return err
	}
	defer windows.FreeLibrary(library)
	taskDialog, err := windows.GetProcAddress(library, "TaskDialog")
	if err != nil {
		return errNoTaskDialog
	}

	title, detail := splitMessage(message)
	texts := make([]*uint16, 3)
	for i, text := range []string{appName, title, detail} {
		if text == "" {
			continue
		}
		if texts[i], err = windows.UTF16PtrFromString(text); err != nil {
			return err
		}
	}
	const okButton, warningIcon = 0x1, 0xFFFF // TDCBF_OK_BUTTON, TD_WARNING_ICON
	result, _, _ := syscall.SyscallN(taskDialog, 0, 0,
		uintptr(unsafe.Pointer(texts[0])), uintptr(unsafe.Pointer(texts[1])), uintptr(unsafe.Pointer(texts[2])),
		okButton, warningIcon, 0)
	runtime.KeepAlive(texts)
	if result != 0 {
		return errNoTaskDialog
	}
	return nil
}
