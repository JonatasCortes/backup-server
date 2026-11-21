package storage

import (
    "errors"
    "fmt"
    "os"
    "path/filepath"
	"context"
	"crypto/sha256"
	"io"
	"encoding/hex"
	"log/slog"
	"backup-server/model"
)

// Blobs stores the content of files, one folder per member. It is safe for concurrent use.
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

// NewBlobs creates the blob storage and deletes the leftovers of interrupted uploads (the tmp folder of every member).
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

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// Put stores the blob read from data under hash. It returns model.ErrInvalidHash when the SHA-256 of data is not hash. Sending a blob that already exists is not an error.
func (b *Blobs) Put(ctx context.Context, memberID, hash string, data io.Reader) error {

	if err := ctx.Err(); err != nil {
		return err
	}

	finalPath, err := blobPath(b.dataDir, memberID, hash)
	if err != nil {
		return err
	}

	memberDir, err := MemberDir(b.dataDir, memberID)
	if err != nil {
		return fmt.Errorf("member id: %w", model.ErrInvalidInput)
	}
	tmpDir := filepath.Join(memberDir, "tmp")
	if err := ensureDir(tmpDir); err != nil {
		return fmt.Errorf("creating tmp directory: %w", err)
	}
	tmp, err := os.CreateTemp(tmpDir, "blob-*")
	if err != nil {
		return fmt.Errorf("creating temporary blob file: %w", err)
	}

	// Limpeza: fecha e apaga o temporário em qualquer saída que não
	// tenha terminado com o Rename bem-sucedido. Fechar antes de apagar
	// é necessário no Windows; um segundo Close apenas devolve erro,
	// que ignoramos.
	done := false
	defer func() {
		if !done {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), ctxReader{ctx: ctx, r: data}); err != nil {
		return fmt.Errorf("copying blob content: %w", err)
	}

	if got := hex.EncodeToString(h.Sum(nil)); got != hash {
		return fmt.Errorf("content does not match the informed hash: %w", model.ErrInvalidHash)
	}

	if _, err := os.Stat(finalPath); err == nil {
		slog.Debug("blob already stored", "member_id", memberID, "hash", hash)
		return nil
	}

	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("syncing temporary blob file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing temporary blob file: %w", err)
	}
	blobsDir := filepath.Join(memberDir, "blobs")
	if err := ensureDir(blobsDir); err != nil {
		return fmt.Errorf("creating blobs directory: %w", err)
	}
	if err := ensureDir(filepath.Dir(finalPath)); err != nil {
		return fmt.Errorf("creating blob prefix directory: %w", err)
	}

	if err := os.Rename(tmp.Name(), finalPath); err != nil {
		if _, statErr := os.Stat(finalPath); statErr == nil {
			slog.Debug("blob already stored", "member_id", memberID, "hash", hash)
			return nil
		}
		return fmt.Errorf("moving blob into place: %w", err)
	}
	done = true

	slog.Debug("blob stored", "member_id", memberID, "hash", hash)
	return nil
}

// Missing returns the hashes the member does not have, in the order received and without repeating any. It never returns nil without an error.
func (b *Blobs) Missing(ctx context.Context, memberID string, hashes []string) ([]string, error) {
	missing := make([]string, 0, len(hashes))
	seen := make(map[string]struct{}, len(hashes))

	for _, hash := range hashes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		path, err := blobPath(b.dataDir, memberID, hash)
		if err != nil {
			return nil, err
		}

		if _, ok := seen[hash]; ok {
			continue
		}
		seen[hash] = struct{}{}

		if _, err := os.Stat(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				missing = append(missing, hash)
				continue
			}
			return nil, fmt.Errorf("checking blob %s: %w", hash, err)
		}
	}

	return missing, nil
}

// Open returns the blob and its size in bytes. The caller must close it. It returns model.ErrNotFound when the member does not have the blob.
func (b *Blobs) Open(ctx context.Context, memberID, hash string) (io.ReadCloser, int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}

	path, err := blobPath(b.dataDir, memberID, hash)
	if err != nil {
		return nil, 0, err
	}

	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, fmt.Errorf("blob %s: %w", hash, model.ErrNotFound)
		}
		return nil, 0, fmt.Errorf("opening blob %s: %w", hash, err)
	}

	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, 0, fmt.Errorf("reading size of blob %s: %w", hash, err)
	}

	return file, info.Size(), nil
}

