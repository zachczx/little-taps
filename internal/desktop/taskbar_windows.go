//go:build (desktop || bindings) && windows

package desktop

import (
	"os"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

type taskbarState uint32

const (
	taskbarNone          taskbarState = 0x0
	taskbarIndeterminate taskbarState = 0x1
	taskbarNormal        taskbarState = 0x2
	taskbarError         taskbarState = 0x4
	taskbarPaused        taskbarState = 0x8
)

type taskbarMsg struct {
	state     taskbarState
	completed uint64
	total     uint64
	flash     bool
}

var (
	taskbarOnce sync.Once
	taskbarCh   chan taskbarMsg

	user32DLL          = syscall.NewLazyDLL("user32.dll")
	procFindWindowW    = user32DLL.NewProc("FindWindowW")
	procGetWindowPID   = user32DLL.NewProc("GetWindowThreadProcessId")
	procFlashWindowEx  = user32DLL.NewProc("FlashWindowEx")
	ole32DLL           = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx = ole32DLL.NewProc("CoInitializeEx")
	procCoCreateInst   = ole32DLL.NewProc("CoCreateInstance")
	clsidTaskbarList   = guid{0x56FDF344, 0xFD6D, 0x11D0, [8]byte{0x95, 0x8A, 0x00, 0x60, 0x97, 0xC9, 0xA0, 0x90}}
	iidITaskbarList3   = guid{0xEA1AFB91, 0x9E28, 0x4B86, [8]byte{0x90, 0xE9, 0x9E, 0x9F, 0x8A, 0x5E, 0xEF, 0xAF}}
)

type guid struct {
	data1 uint32
	data2 uint16
	data3 uint16
	data4 [8]byte
}

type flashWInfo struct {
	cbSize    uint32
	hwnd      uintptr
	dwFlags   uint32
	uCount    uint32
	dwTimeout uint32
}

type iTaskbarList3Vtbl struct {
	queryInterface       uintptr
	addRef               uintptr
	release              uintptr
	hrInit               uintptr
	addTab               uintptr
	deleteTab            uintptr
	activateTab          uintptr
	setActiveAlt         uintptr
	markFullscreenWindow uintptr
	setProgressValue     uintptr
	setProgressState     uintptr
}

type iTaskbarList3 struct {
	vtbl *iTaskbarList3Vtbl
}

func startTaskbarWorker() {
	taskbarOnce.Do(func() {
		taskbarCh = make(chan taskbarMsg, 16)
		go func() {
			// COM taskbar interfaces require an STA thread.
			runtime.LockOSThread()
			const coinitApartmentThreaded = 0x2
			_, _, _ = procCoInitializeEx.Call(0, coinitApartmentThreaded)

			var tbl *iTaskbarList3
			const clsctxInprocServer = 0x1
			hr, _, _ := procCoCreateInst.Call(
				uintptr(unsafe.Pointer(&clsidTaskbarList)),
				0,
				clsctxInprocServer,
				uintptr(unsafe.Pointer(&iidITaskbarList3)),
				uintptr(unsafe.Pointer(&tbl)),
			)
			if hr == 0 && tbl != nil {
				_, _, _ = syscall.SyscallN(tbl.vtbl.hrInit, uintptr(unsafe.Pointer(tbl)))
			} else {
				tbl = nil
			}

			for msg := range taskbarCh {
				hwnd := findOwnWindow()
				if hwnd == 0 {
					continue
				}
				if msg.flash {
					flashWindow(hwnd)
					continue
				}
				if tbl == nil {
					continue
				}
				_, _, _ = syscall.SyscallN(tbl.vtbl.setProgressState, uintptr(unsafe.Pointer(tbl)), hwnd, uintptr(msg.state))
				if msg.state == taskbarNormal && msg.total > 0 {
					_, _, _ = syscall.SyscallN(tbl.vtbl.setProgressValue, uintptr(unsafe.Pointer(tbl)), hwnd, uintptr(msg.completed), uintptr(msg.total))
				}
			}
		}()
	})
}

func findOwnWindow() uintptr {
	title, err := syscall.UTF16PtrFromString("Small Wonder Scraper")
	if err != nil {
		return 0
	}
	hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(title)))
	runtime.KeepAlive(title)
	if hwnd == 0 {
		return 0
	}
	var pid uint32
	_, _, _ = procGetWindowPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if int(pid) != os.Getpid() {
		return 0
	}
	return hwnd
}

func flashWindow(hwnd uintptr) {
	// FLASHW_TRAY | FLASHW_TIMERNOFG flashes the taskbar button until focused.
	const flags = 0x00000002 | 0x0000000C
	info := flashWInfo{
		hwnd:    hwnd,
		dwFlags: flags,
	}
	info.cbSize = uint32(unsafe.Sizeof(info))
	_, _, _ = procFlashWindowEx.Call(uintptr(unsafe.Pointer(&info)))
}

func setTaskbarProgress(state taskbarState, completed, total uint64) {
	startTaskbarWorker()
	select {
	case taskbarCh <- taskbarMsg{state: state, completed: completed, total: total}:
	default:
	}
}

func flashTaskbarAttention() {
	startTaskbarWorker()
	select {
	case taskbarCh <- taskbarMsg{flash: true}:
	default:
	}
}
