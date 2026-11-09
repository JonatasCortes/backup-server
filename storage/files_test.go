package storage

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteFileAtomicNewFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.txt")
	want := []byte("hello")

	if err := WriteFileAtomic(path, want, 0o600); err != nil {
		t.Fatalf("WriteFileAtomic failed: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading file: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("content = %q, want %q", got, want)
	}
}

func TestWriteFileAtomicOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.txt")

	for _, content := range []string{"a much longer first content", "short"} {
		if err := WriteFileAtomic(path, []byte(content), 0o600); err != nil {
			t.Fatalf("WriteFileAtomic failed: %v", err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading file: %v", err)
		}
		if string(got) != content {
			t.Errorf("content = %q, want %q", got, content)
		}
	}
}

func TestWriteFileAtomicEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.txt")

	if err := WriteFileAtomic(path, nil, 0o600); err != nil {
		t.Fatalf("WriteFileAtomic failed: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("file not created: %v", err)
	}
	if info.Size() != 0 {
		t.Errorf("size = %d, want 0", info.Size())
	}
}

func TestWriteFileAtomicLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.txt")

	if err := WriteFileAtomic(path, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFileAtomic failed: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading folder: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "file.txt" {
		t.Errorf("folder has %d entries, want only file.txt", len(entries))
	}
}

func TestWriteFileAtomicMissingFolder(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "missing", "file.txt")

	if err := WriteFileAtomic(path, nil, 0o600); err == nil {
		t.Fatal("expected error, got nil")
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("reading folder: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("expected nothing created, found %d entries", len(entries))
	}
}

func TestWriteFileAtomicDestinationIsFolder(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "dest")
	if err := os.Mkdir(dest, 0o700); err != nil {
		t.Fatalf("creating folder: %v", err)
	}

	if err := WriteFileAtomic(dest, []byte("x"), 0o600); err == nil {
		t.Fatal("expected error, got nil")
	}

	info, err := os.Stat(dest)
	if err != nil {
		t.Fatalf("destination folder is gone: %v", err)
	}
	if !info.IsDir() {
		t.Errorf("destination is no longer a folder")
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("reading folder: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "dest" {
		t.Errorf("temporary file left behind: %v", entries)
	}
}

func TestWriteFileAtomicPermission(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file permissions are ignored on Windows")
	}

	path := filepath.Join(t.TempDir(), "file.txt")
	if err := WriteFileAtomic(path, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFileAtomic failed: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("mode = %o, want 600", got)
	}
}

func TestEnsureDirNew(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new")

	if err := ensureDir(path); err != nil {
		t.Fatalf("ensureDir failed: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("folder not created: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("%q is not a folder", path)
	}
	if runtime.GOOS != "windows" {
		if got := info.Mode().Perm(); got != 0o700 {
			t.Errorf("mode = %o, want 700", got)
		}
	}
}

func TestEnsureDirExisting(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "existing")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatalf("creating folder: %v", err)
	}
	file := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("writing file: %v", err)
	}

	if err := ensureDir(dir); err != nil {
		t.Fatalf("ensureDir failed: %v", err)
	}

	if _, err := os.Stat(file); err != nil {
		t.Errorf("file inside the folder is gone: %v", err)
	}
}

func TestEnsureDirTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "twice")

	for i := 1; i <= 2; i++ {
		if err := ensureDir(path); err != nil {
			t.Fatalf("call %d: ensureDir failed: %v", i, err)
		}
	}
}

func TestEnsureDirMissingParent(t *testing.T) {
	root := t.TempDir()

	if err := ensureDir(filepath.Join(root, "a", "b")); err == nil {
		t.Fatal("expected error, got nil")
	}

	if _, err := os.Stat(filepath.Join(root, "a")); !os.IsNotExist(err) {
		t.Errorf("parent folder should not have been created, err = %v", err)
	}
}

func TestEnsureDirPathIsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatalf("writing file: %v", err)
	}

	if err := ensureDir(path); err == nil {
		t.Fatal("expected error, got nil")
	}
}
