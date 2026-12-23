//go:build unix

package engine

import (
	"os/exec"
	"syscall"
)

// detach puts the engine's process in its own group. Ctrl-C then reaches only
// DistroLab, which stops the containers in order.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
