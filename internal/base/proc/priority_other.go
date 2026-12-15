//go:build !windows

package proc

import (
	"os/exec"
	"syscall"
)

// LowPriority is a no-op off Windows; unix sets niceness after start.
func LowPriority(*exec.Cmd) {}

// LowPriorityStarted renices a started command to below-normal priority,
// for background helpers (indexers) that must not starve the user's machine.
func LowPriorityStarted(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, cmd.Process.Pid, 10)
}

// DemoteSelf renices this process to below-normal (nice 10), so everything it
// does yields each core it races for to the user's foreground windows. The
// host calls it at startup: a turn is important, but no turn is worth a
// stutter in the window the user is looking at.
func DemoteSelf() {
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, 10)
}

// priorityClass is a no-op off Windows; tests assert nothing there.
func priorityClass() uint32 { return 0 }
