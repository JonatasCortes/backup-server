package api

import (
	"context"
	"io"
	"net/http"

	"backup-server/model"
)

// BlobReader opens stored blobs.
type BlobReader interface {
	Open(ctx context.Context, memberID, hash string) (io.ReadCloser, int64, error)
}

// SnapshotStore lists, reads and deletes snapshots.
type SnapshotStore interface {
	List(ctx context.Context, memberID, folder string) ([]model.SnapshotSummary, error)
	Get(ctx context.Context, memberID, snapshotID string) (model.Snapshot, error)
	Delete(ctx context.Context, memberID, snapshotID string) error
}

// restoreHandlers holds the routes that read data from the server.
type restoreHandlers struct {
	blobs     BlobReader
	snapshots SnapshotStore
}

func (h *restoreHandlers) listSnapshots(w http.ResponseWriter, r *http.Request, member model.Member) {
	notImplemented(w)
}

func (h *restoreHandlers) getSnapshot(w http.ResponseWriter, r *http.Request, member model.Member) {
	notImplemented(w)
}

func (h *restoreHandlers) getBlob(w http.ResponseWriter, r *http.Request, member model.Member) {
	notImplemented(w)
}

func (h *restoreHandlers) deleteSnapshot(w http.ResponseWriter, r *http.Request, member model.Member) {
	notImplemented(w)
}
