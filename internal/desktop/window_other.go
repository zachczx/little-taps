//go:build (desktop || bindings) && !windows

package desktop

// pointOnMonitor cannot check monitors here, so it trusts the saved position.
func pointOnMonitor(x, y int) bool { return true }

// moveWindow reports that the window was not moved, so the caller falls back
// to Wails.
func moveWindow(x, y int) bool { return false }

func systemPrefersDark() bool { return false }

func supportsMica() bool { return false }
