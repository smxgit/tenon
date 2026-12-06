//go:build windows

package devtest

import (
	"os/exec"
	"strconv"
)

// killGroup makes canceling cmd kill its process tree: Windows has no
// process groups to signal, and killing go test alone would leave the
// test binary running. taskkill ships with Windows.
func killGroup(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
		if err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
}
