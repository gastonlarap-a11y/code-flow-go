//go:build !windows

package terminal

import (
	"os/exec"
	"syscall"
)

// becomeTerminalSession makes the shell the leader of a new session whose controlling terminal is
// the PTY (FILE-019).
//
// xpty's Unix Start is a bare `cmd.Start()`, so without this the shell has no controlling
// terminal at all, and two things a terminal is for silently stop working: a resize never reaches
// it (the kernel sends SIGWINCH to the terminal's foreground process group, and there is none), and
// Ctrl+C never interrupts a command (the line discipline turns it into SIGINT for that same group).
// Measured: `$COLUMNS` stayed at the width the PTY opened with while `tput cols` read the new one.
//
// Setsid replaces proc's Setpgid rather than adding to it: a session leader already leads a process
// group whose id is its pid — what proc's tree kill addresses — and setpgid on a session leader
// fails with EPERM, so asking for both would fail every start.
//
// Ctty 0 is the child's stdin, which xpty points at the PTY's slave end.
func becomeTerminalSession(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = false
	cmd.SysProcAttr.Setsid = true
	cmd.SysProcAttr.Setctty = true
	cmd.SysProcAttr.Ctty = 0
}
