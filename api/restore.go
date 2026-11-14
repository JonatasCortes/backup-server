package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strconv"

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

// snapshotList is the JSON answer of GET /v1/snapshots.
type snapshotList struct {
	Snapshots []model.SnapshotSummary `json:"snapshots"`
}

// restoreHandlers holds the routes that read data from the server.
type restoreHandlers struct {
	blobs     BlobReader
	snapshots SnapshotStore
}

// nonNilSlice returns an empty slice instead of nil, so JSON encodes [] and not null.
func nonNilSlice[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

func (h *restoreHandlers) listSnapshots(w http.ResponseWriter, r *http.Request, member model.Member) {
	folder := r.URL.Query().Get("folder")

	summaries, err := h.snapshots.List(r.Context(), member.ID, folder)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, snapshotList{Snapshots: nonNilSlice(summaries)})
}

func (h *restoreHandlers) getSnapshot(w http.ResponseWriter, r *http.Request, member model.Member) {
	snapshotID := r.PathValue("snapshot_id")

	snapshot, err := h.snapshots.Get(r.Context(), member.ID, snapshotID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	snapshot.Files = nonNilSlice(snapshot.Files)
	writeJSON(w, http.StatusOK, snapshot)
}

func (h *restoreHandlers) getBlob(w http.ResponseWriter, r *http.Request, member model.Member) {
	hash := r.PathValue("hash")

	content, size, err := h.blobs.Open(r.Context(), member.ID, hash)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	defer content.Close()

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.WriteHeader(http.StatusOK)

	if _, err := io.Copy(w, content); err != nil {
		slog.Warn("blob download interrupted", "member_id", member.ID, "error", err)
	}
}

func (h *restoreHandlers) deleteSnapshot(w http.ResponseWriter, r *http.Request, member model.Member) {
	snapshotID := r.PathValue("snapshot_id")

	if err := h.snapshots.Delete(r.Context(), member.ID, snapshotID); err != nil {
		writeServiceError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
