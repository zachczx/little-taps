//go:build (desktop || bindings) && windows

package desktop

import (
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	procMonitorFromPoint = user32DLL.NewProc("MonitorFromPoint")
	procSetWindowPos     = user32DLL.NewProc("SetWindowPos")
	procSystemParamsInfo = user32DLL.NewProc("SystemParametersInfoW")
)

// pointOnMonitor reports whether a point in virtual-screen coordinates lies
// on a connected monitor, including ones left of or above the primary.
func pointOnMonitor(x, y int) bool {
	const monitorDefaultToNull = 0
	// POINT is passed by value: on 64-bit Windows its two int32s fill one
	// register, x in the low half.
	packed := uintptr(uint32(int32(x))) | uintptr(uint32(int32(y)))<<32
	monitor, _, _ := procMonitorFromPoint.Call(packed, monitorDefaultToNull)
	return monitor != 0
}

// moveWindow places the window's top-left corner at x, y in virtual-screen
// coordinates, the ones Wails' WindowGetPosition returns. Wails'
// WindowSetPosition adds the current monitor's work-area origin, so it
// cannot restore a position saved on another monitor.
func moveWindow(x, y int) bool {
	hwnd := findOwnWindow()
	if hwnd == 0 {
		return false
	}
	const swpNoSize, swpNoZOrder, swpNoActivate = 0x0001, 0x0004, 0x0010
	ok, _, _ := procSetWindowPos.Call(hwnd, 0, uintptr(int32(x)), uintptr(int32(y)), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
	return ok != 0
}

// systemPrefersDark reports whether Windows is set to dark mode for apps.
func systemPrefersDark() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	light, _, err := key.GetIntegerValue("AppsUseLightTheme")
	return err == nil && light == 0
}

// micaBuild is Windows 11 22H2, the first with the backdrop Wails asks for.
// Older versions would get a plain blur of whatever is behind the window.
const micaBuild = 22621

// supportsMica reports whether the window can sit on Windows' Mica backdrop.
// Windows draws none with its transparency effects off or in a contrast theme.
func supportsMica() bool {
	if _, _, build := windows.RtlGetNtVersionNumbers(); build < micaBuild {
		return false
	}
	return transparencyEffectsOn() && !contrastThemeOn()
}

func transparencyEffectsOn() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	on, _, err := key.GetIntegerValue("EnableTransparency")
	return err == nil && on != 0
}

func contrastThemeOn() bool {
	const spiGetHighContrast, hcfHighContrastOn = 0x0042, 0x0001
	info := struct {
		size   uint32
		flags  uint32
		scheme *uint16
	}{}
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, _ := procSystemParamsInfo.Call(spiGetHighContrast, uintptr(info.size), uintptr(unsafe.Pointer(&info)), 0)
	return ok != 0 && info.flags&hcfHighContrastOn != 0
}
