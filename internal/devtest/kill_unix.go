//go:build unix

package devtest

import (
	"os/exec"
	"syscall"
)

// killGroup makes canceling cmd kill its whole process group: go test and
// the test binaries it runs.
func killGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
