//go:build windows

package terminal

import "os/exec"

// becomeTerminalSession has nothing to do on Windows: ConPTY attaches the console itself, and
// resizes and Ctrl+C travel through it rather than through signals.
func becomeTerminalSession(*exec.Cmd) {}
