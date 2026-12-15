//go:build windows

package proc

import (
	"os/exec"
	"testing"
)

func TestLowPrioritySetsBelowNormalClass(t *testing.T) {
	cmd := exec.Command("cmd", "/c", "echo", "hi")
	HideWindow(cmd)
	LowPriority(cmd)
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&belowNormalPriorityClass == 0 {
		t.Fatalf("BELOW_NORMAL_PRIORITY_CLASS not set; CreationFlags=%#x", cmd.SysProcAttr.CreationFlags)
	}
	if cmd.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatal("LowPriority must not clobber HideWindow's flags")
	}
}

// A busy turn must never out-race the window the user is looking at, so the
// host demotes itself at startup and the OS scheduler does the yielding.
func TestDemoteSelfRunsBelowNormal(t *testing.T) {
	DemoteSelf()
	if got := priorityClass(); got != belowNormalPriorityClass {
		t.Fatalf("priority class after DemoteSelf = %#x, want %#x", got, belowNormalPriorityClass)
	}
}
