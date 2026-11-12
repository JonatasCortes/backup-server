package model

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ValidFolderName reports whether name has 1 to 64 characters, no control characters, and no space at the start or at the end.
func ValidFolderName(name string) bool {
	count := utf8.RuneCountInString(name)

	if !(count >= 1 && count <= 64) {
		return false
	}

	if name != strings.TrimSpace(name) {
		return false
	}

	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}

	return true
}

// ValidLabel reports whether label has at most 100 characters and no control characters. An empty label is valid.
func ValidLabel(label string) bool {
	count := utf8.RuneCountInString(label)

	if count > 100 {
		return false
	}

	for _, r := range label {
		if unicode.IsControl(r) {
			return false
		}
	}

	return true
}

// ValidFilePath reports whether path is a safe relative path inside a protected folder: 1 to 4096 characters, "/" as separator, no "\", no leading "/", no empty, "." or ".." segment, and no control characters.
func ValidFilePath(path string) bool {
	count := utf8.RuneCountInString(path)

	if !(count >= 1 && count <= 4096) {
		return false
	}
	if strings.Contains(path, "\\") {
		return false
	}

	segments := strings.Split(path, "/")

	for _, segment := range segments {

		if segment == "" || segment == "." || segment == ".." {
			return false
		}

		for _, r := range segment {
			if unicode.IsControl(r) {
				return false
			}
		}
	}

	return true
}

// ValidateFiles checks every entry of a snapshot's file list. The returned error satisfies errors.Is(err, ErrInvalidInput) and names the failing entry as files[i].
func ValidateFiles(files []FileEntry) error {

	seen := make(map[string]bool)

	for i, file := range files {

		if !ValidFilePath(file.Path) {
			return fmt.Errorf("files[%d]: invalid path: %w", i, ErrInvalidInput)
		}

		if file.Size < 0 {
			return fmt.Errorf("files[%d]: invalid size: %w", i, ErrInvalidInput)
		}

		if !ValidHash(file.Hash) {
			return fmt.Errorf("files[%d]: invalid hash: %w", i, ErrInvalidInput)
		}

		if file.ModTime.IsZero() {
			return fmt.Errorf("files[%d]: invalid mod_time: %w", i, ErrInvalidInput)
		}

		if seen[file.Path] {
			return fmt.Errorf("files[%d]: duplicate path: %w", i, ErrInvalidInput)
		}

		seen[file.Path] = true
	}

	return nil
}
