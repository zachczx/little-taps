//go:build !windows

// Package proc adjusts how child processes start.
package proc

import "os/exec"

// HideWindow does nothing outside Windows, where child processes open no
// console window.
func HideWindow(*exec.Cmd) {}
