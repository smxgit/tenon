//go:build !unix && !windows

package devtest

import "os/exec"

// killGroup keeps the default: canceling cmd kills go test.
func killGroup(*exec.Cmd) {}
