//go:build !windows

package cli

import (
	"os/exec"
	"syscall"
)

// detach moves cmd out of the terminal's session, so closing the terminal does not stop it.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
