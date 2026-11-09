package api

import (
	"net/http"

	"backup-server/model"
)

// Deps holds everything the HTTP layer depends on.
type Deps struct {
	Auth            Authenticator
	BlobWriter      BlobWriter
	SnapshotCreator SnapshotCreator
	BlobReader      BlobReader
	SnapshotStore   SnapshotStore
}

// NewHandler returns the HTTP handler with every route of the protocol.
func NewHandler(deps Deps) http.Handler {
	backup := &backupHandlers{blobs: deps.BlobWriter, snapshots: deps.SnapshotCreator}
	restore := &restoreHandlers{blobs: deps.BlobReader, snapshots: deps.SnapshotStore}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/backup/propose", requireMember(deps.Auth, backup.propose))
	mux.HandleFunc("PUT /v1/blobs/{hash}", requireMember(deps.Auth, backup.putBlob))
	mux.HandleFunc("POST /v1/snapshots", requireMember(deps.Auth, backup.createSnapshot))
	mux.HandleFunc("GET /v1/snapshots", requireMember(deps.Auth, restore.listSnapshots))
	mux.HandleFunc("GET /v1/snapshots/{snapshot_id}", requireMember(deps.Auth, restore.getSnapshot))
	mux.HandleFunc("GET /v1/blobs/{hash}", requireMember(deps.Auth, restore.getBlob))
	mux.HandleFunc("DELETE /v1/snapshots/{snapshot_id}", requireMember(deps.Auth, restore.deleteSnapshot))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeServiceError(w, r, model.ErrNotFound)
	})
	return mux
}
