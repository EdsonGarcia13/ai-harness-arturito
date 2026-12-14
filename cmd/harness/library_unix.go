//go:build unix

package main

import (
	"golang.org/x/sys/unix"
	"os"
)

func tryLibraryLock(f *os.File) error {
	return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}
