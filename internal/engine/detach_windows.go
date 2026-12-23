package engine

import (
	"os/exec"
	"syscall"
)

// detach keeps Ctrl-C from reaching the engine's process directly.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}
