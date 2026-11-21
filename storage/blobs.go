package storage

import (
    "errors"
    "fmt"
    "os"
    "path/filepath"
	"backup-server/model"
)

type Blobs struct {
	dataDir string
}

func blobPath(dataDir, memberID, hash string) (string, error) {
	if !model.ValidHash(hash) {
		return "", fmt.Errorf("invalid hash: %w", model.ErrInvalidInput)
	}

	memberDir, err := MemberDir(dataDir, memberID)
	if err != nil {
		return "", fmt.Errorf("getting member directory: %w", err)
	}

	return filepath.Join(memberDir, "blobs", hash[:2], hash), nil
}

func NewBlobs(dataDir string) (*Blobs, error) {
	membersRoot := MembersRoot(dataDir)
	entries, err := os.ReadDir(membersRoot)

	//se não achar pasta de membros não é um erro, apenas não tem membros ainda
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Blobs{dataDir: dataDir}, nil
		}
		return nil, fmt.Errorf("reading members directory: %w", err)
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		memberID := entry.Name()
		memberDir, err := MemberDir(dataDir, memberID)
		if err != nil {
			if errors.Is(err, model.ErrInvalidInput) {
				continue
			}
			return nil, fmt.Errorf("getting directory: %w", err)
		}

		tmpDir := filepath.Join(memberDir, "tmp")
		if err := os.RemoveAll(tmpDir); err != nil {
			return nil, fmt.Errorf("removing temporary files: %w", err)
		}
	}

	return &Blobs{dataDir: dataDir}, nil
}


