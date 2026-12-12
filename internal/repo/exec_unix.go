//go:build unix

package repo

import (
	"os/exec"
	"syscall"
)

// detach runs cmd in a session of its own, without a controlling
// terminal: nothing it starts (ssh asking for a passphrase, a hook) can
// read from or draw on grove's screen.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
