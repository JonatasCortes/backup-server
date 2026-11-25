package storage

import (
	"context"
	"fmt"
	"sync"

	"backup-server/model"
)

// BlobChecker tells which blobs a member does not have yet.
type BlobChecker interface {
	Missing(ctx context.Context, memberID string, hashes []string) ([]string, error)
}

// Snapshots stores the snapshots of the members, one JSON file per snapshot.
// It is safe for concurrent use.
type Snapshots struct {
	dataDir string
	blobs   BlobChecker
	mu      sync.Mutex // protects only Create: picking the next number and writing the file
}

// NewSnapshots creates the snapshot storage. blobs is used to check that every
// blob of a new snapshot exists.
func NewSnapshots(dataDir string, blobs BlobChecker) *Snapshots {
	return &Snapshots{dataDir: dataDir, blobs: blobs}
}

// Create validates and stores a new snapshot and returns its summary. It returns
// model.ErrInvalidInput for invalid fields and model.ErrMissingBlobs when the
// member does not have every blob the snapshot cites.
func (s *Snapshots) Create(ctx context.Context, memberID, folderName, label string, files []model.FileEntry) (model.SnapshotSummary, error) {
	return model.SnapshotSummary{}, fmt.Errorf("creating snapshot: not implemented")
}

// Get returns one snapshot with its file list. It returns model.ErrInvalidInput
// for a malformed ID and model.ErrNotFound when the member has no such snapshot.
func (s *Snapshots) Get(ctx context.Context, memberID, snapshotID string) (model.Snapshot, error) {
	return model.Snapshot{}, fmt.Errorf("reading snapshot: not implemented")
}

// List returns the member's snapshots, newest first. A non-empty folder keeps
// only the snapshots of that exact folder name. It never returns nil without an error.
func (s *Snapshots) List(ctx context.Context, memberID, folder string) ([]model.SnapshotSummary, error) {
	return nil, fmt.Errorf("listing snapshots: not implemented")
}

// Delete removes the record of a snapshot. The blobs stay on disk. It returns
// model.ErrNotFound when the member has no such snapshot.
func (s *Snapshots) Delete(ctx context.Context, memberID, snapshotID string) error {
	return fmt.Errorf("deleting snapshot: not implemented")
}
