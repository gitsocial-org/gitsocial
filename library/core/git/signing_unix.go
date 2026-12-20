//go:build !windows

// signing_unix.go - The session of the signing process on Unix
package git

import (
	"os"
	"syscall"
)

// ownSession gives the signing process a session of its own, so no child has a controlling terminal.
func ownSession() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

// stopSession stops the process group of the git process that leads its session, so a signing program does not stay alive.
func stopSession(process *os.Process) error { return syscall.Kill(-process.Pid, syscall.SIGKILL) }
