//go:build !windows

package fileutil

import "os"

func replace(source, target string) error {
	return os.Rename(source, target)
}

// Open opens a file that may be replaced concurrently.
func Open(path string) (*os.File, error) { return os.Open(path) }
