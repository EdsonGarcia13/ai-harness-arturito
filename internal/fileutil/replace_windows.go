package fileutil

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

func replace(source, target string) error {
	// Windows readers may briefly open the destination without FILE_SHARE_DELETE.
	// MoveFileEx can report either sharing violation or access denied for that case.
	deadline := time.Now().Add(time.Second)
	for {
		err := os.Rename(source, target)
		blocked := errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
		if !blocked || time.Now().After(deadline) {
			return err
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Open retries brief sharing violations while MoveFileEx replaces a file.
func Open(path string) (*os.File, error) {
	deadline := time.Now().Add(time.Second)
	for {
		f, err := os.Open(path)
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) || time.Now().After(deadline) {
			return f, err
		}
		time.Sleep(5 * time.Millisecond)
	}
}
