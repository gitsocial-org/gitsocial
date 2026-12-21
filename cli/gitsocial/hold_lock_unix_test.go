//go:build unix

// hold_lock_unix_test.go - An exclusive lock of a file for a test, as a reseed of the cache holds it
package main

import (
	"os"
	"syscall"
)

// holdExclusive takes the exclusive lock of the file with no wait; the close of the file releases it.
func holdExclusive(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}
