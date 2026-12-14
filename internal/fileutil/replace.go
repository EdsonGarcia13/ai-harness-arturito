package fileutil

import (
	"io"
	"os"
	"path/filepath"
)

// Replace publishes complete contents from a temporary file on the same volume.
// If replacement fails, readers can still open the previous file.
func Replace(target string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(target), ".arturito-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return replace(f.Name(), target)
}

// Read opens a file that may be replaced concurrently.
func Read(path string) ([]byte, error) {
	f, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}
