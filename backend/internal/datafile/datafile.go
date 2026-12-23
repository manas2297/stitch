// Package datafile guards the JSON files in ~/.stitch, which the app and `stitch mcp`
// processes read and write at the same time.
package datafile

import (
	"fmt"
	"os"
	"path/filepath"
)

// Lock waits for exclusive use of path across processes. Hold it for a whole
// read-modify-write. The lock is a separate file because Write replaces path.
func Lock(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, fmt.Errorf("could not lock %s: %w", path, err)
	}
	return func() {
		unlockFile(f)
		f.Close()
	}, nil
}

// Write replaces path through a temp file and rename, so nobody ever sees half a file.
func Write(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op once renamed
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
