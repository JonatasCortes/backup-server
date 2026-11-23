package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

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

// proposeRequest is the JSON body of POST /v1/backup/propose.
type proposeRequest struct {
	Hashes []string `json:"hashes"`
}

// proposeResponse is the JSON answer of POST /v1/backup/propose.
type proposeResponse struct {
	Missing []string `json:"missing"`
}

// createSnapshotRequest is the JSON body of POST /v1/snapshots.
type createSnapshotRequest struct {
	FolderName string            `json:"folder_name"`
	Label      string            `json:"label"`
	Files      []model.FileEntry `json:"files"`
}

// snapshotCreated is the JSON answer of POST /v1/snapshots.
type snapshotCreated struct {
	ID        string    `json:"snapshot_id"`
	CreatedAt time.Time `json:"created_at"`
}

func (h *backupHandlers) propose(w http.ResponseWriter, r *http.Request, member model.Member) {
	var req proposeRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, r, err)
		return
	}
	// A nil list means the field was absent or null; an empty list is valid.
	if req.Hashes == nil {
		writeServiceError(w, r, fmt.Errorf("hashes is required: %w", model.ErrInvalidInput))
		return
	}

	missing, err := h.blobs.Missing(r.Context(), member.ID, req.Hashes)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if missing == nil {
		missing = []string{}
	}
	writeJSON(w, http.StatusOK, proposeResponse{Missing: missing})
}

func (h *backupHandlers) putBlob(w http.ResponseWriter, r *http.Request, member model.Member) {
	// The body goes straight to the storage, which writes it as a stream.
	if err := h.blobs.Put(r.Context(), member.ID, r.PathValue("hash"), r.Body); err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (h *backupHandlers) createSnapshot(w http.ResponseWriter, r *http.Request, member model.Member) {
	var req createSnapshotRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, r, err)
		return
	}
	// A nil list means the field was absent or null; an empty list is valid.
	if req.Files == nil {
		writeServiceError(w, r, fmt.Errorf("files is required: %w", model.ErrInvalidInput))
		return
	}

	summary, err := h.snapshots.Create(r.Context(), member.ID, req.FolderName, req.Label, req.Files)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, snapshotCreated{ID: summary.ID, CreatedAt: summary.CreatedAt})
}
