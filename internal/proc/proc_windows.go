// Package proc adjusts how child processes start.
package proc

import (
	"os/exec"
	"syscall"
)

// createNoWindow gives a console program a console without a window.
const createNoWindow = 0x08000000

// HideWindow stops cmd, and console programs it starts, from opening a console
// window. A GUI app otherwise gets a new window, which takes focus, for every
// console program it runs.
func HideWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}
