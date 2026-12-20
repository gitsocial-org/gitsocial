//go:build windows

// signing_windows.go - The signing process on Windows, which has no session rule
package git

import (
	"os"
	"syscall"
)

// ownSession gives no attribute: Windows has no session rule.
func ownSession() *syscall.SysProcAttr { return nil }

// stopSession stops the git process: Windows has no process group of the session.
func stopSession(process *os.Process) error { return process.Kill() }
