//go:build windows

package proc

import (
	"os/exec"
	"syscall"
)

const belowNormalPriorityClass = 0x00004000 // BELOW_NORMAL_PRIORITY_CLASS

var (
	kernel32              = syscall.NewLazyDLL("kernel32.dll")
	procGetCurrentProcess = kernel32.NewProc("GetCurrentProcess")
	procSetPriorityClass  = kernel32.NewProc("SetPriorityClass")
	procGetPriorityClass  = kernel32.NewProc("GetPriorityClass")
)

// LowPriority marks a not-yet-started command to run below normal priority,
// for background helpers (indexers) that must not starve the user's machine.
func LowPriority(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= belowNormalPriorityClass
}

// LowPriorityStarted is a no-op on Windows; priority is set at creation.
func LowPriorityStarted(*exec.Cmd) {}

// DemoteSelf drops this process to below-normal priority, so everything it
// does yields each core it races for to the user's foreground windows. The
// host calls it at startup: a turn is important, but no turn is worth a
// stutter in the window the user is looking at.
func DemoteSelf() {
	handle, _, _ := procGetCurrentProcess.Call()
	procSetPriorityClass.Call(handle, belowNormalPriorityClass)
}

// priorityClass reports the caller's own priority class, for tests.
func priorityClass() uint32 {
	handle, _, _ := procGetCurrentProcess.Call()
	class, _, _ := procGetPriorityClass.Call(handle)
	return uint32(class)
}
