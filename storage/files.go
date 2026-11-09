package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// WriteFileAtomic writes data to path through a temporary file in the same
// folder, so path always holds either its old content or the new one, never a
// partial write. The folder of path must already exist. Any existing file at
// path is replaced.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("creating temporary file: %w", err)
	}
	tmpName := f.Name()
	done := false
	closed := false
	defer func() {
		if done {
			return
		}
		if !closed {
			_ = f.Close()
		}
		_ = os.Remove(tmpName)
	}()
	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("writing temporary file: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("syncing temporary file: %w", err)
	}
	if err := f.Chmod(perm); err != nil {
		return fmt.Errorf("setting file permission: %w", err)
	}
	closed = true
	if err := f.Close(); err != nil {
		return fmt.Errorf("closing temporary file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replacing destination file: %w", err)
	}
	done = true
	return nil
}

// ensureDir creates the folder at path with permission 0700 and returns nil
// when it already exists. It never creates parent folders, so a folder whose
// parent was removed is never brought back.
func ensureDir(path string) error {
	err := os.Mkdir(path, 0o700)

	if err == nil {
		return nil
	}
	if !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("creating folder: %w", err)
	}

	info, statErr := os.Stat(path)

	if statErr != nil {
		return fmt.Errorf("checking existing folder: %w", statErr)
	}
	if !info.IsDir() {
		return fmt.Errorf("checking existing folder: %w", err)
	}
	return nil
}
