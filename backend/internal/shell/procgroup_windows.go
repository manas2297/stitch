//go:build windows

package shell

import "os/exec"

// setProcessGroup is a no-op on Windows; the default Cancel kills only the shell.
func setProcessGroup(cmd *exec.Cmd) {}
