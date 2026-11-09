package api

import (
	"context"
	"io"
	"net/http"

	"backup-server/model"
)

// BlobWriter stores blobs and tells which ones are missing.
type BlobWriter interface {
	Put(ctx context.Context, memberID, hash string, data io.Reader) error
	Missing(ctx context.Context, memberID string, hashes []string) ([]string, error)
}

// SnapshotCreator creates snapshots.
type SnapshotCreator interface {
	Create(ctx context.Context, memberID, folderName, label string, files []model.FileEntry) (model.SnapshotSummary, error)
}

// backupHandlers holds the routes that send data to the server.
type backupHandlers struct {
	blobs     BlobWriter
	snapshots SnapshotCreator
}

func (h *backupHandlers) propose(w http.ResponseWriter, r *http.Request, member model.Member) {
	notImplemented(w)
}

func (h *backupHandlers) putBlob(w http.ResponseWriter, r *http.Request, member model.Member) {
	notImplemented(w)
}

func (h *backupHandlers) createSnapshot(w http.ResponseWriter, r *http.Request, member model.Member) {
	notImplemented(w)
}
