//go:build (desktop || bindings) && !windows

package desktop

type taskbarState uint32

const (
	taskbarNone          taskbarState = 0
	taskbarIndeterminate taskbarState = 1
	taskbarNormal        taskbarState = 2
	taskbarError         taskbarState = 4
	taskbarPaused        taskbarState = 8
)

func setTaskbarProgress(taskbarState, uint64, uint64) {}

func flashTaskbarAttention() {}
