//go:build !unix

// hold_lock_other_test.go - No exclusive lock of a file for a test on a system with no flock
package main

import (
	"errors"
	"os"
)

// holdExclusive reports that this system has no flock, so the case is skipped.
func holdExclusive(*os.File) error {
	return errors.New("no flock on this system")
}
