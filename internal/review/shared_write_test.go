package review

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestSharedJSONReadersSeeCompleteFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.json")
	a := map[string]string{"data": strings.Repeat("a", 50000)}
	b := map[string]string{"data": strings.Repeat("b", 50000)}
	if err := writeJSONFile(path, a); err != nil {
		t.Fatal(err)
	}
	previous, err := readProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSONFile(path, b); err != nil {
		t.Fatal(err)
	}
	next, err := readProfile(path)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		for range 120 {
			for _, doc := range []map[string]string{a, b} {
				if err := writeJSONFile(path, doc); err != nil {
					done <- err
					return
				}
			}
		}
		done <- nil
	}()
	var unexpected error
	for range 700 {
		data, err := readProfile(path)
		if err != nil {
			unexpected = err
			break
		} else if !bytes.Equal(data, previous) && !bytes.Equal(data, next) {
			t.Errorf("observed incomplete file with %d bytes", len(data))
			break
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if unexpected != nil {
		t.Fatal(unexpected)
	}
}
