package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"backup-server/model"
)

const snapshotFileExt = ".json"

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

// snapshotsDir returns the folder that holds the snapshots of one member. It
// returns model.ErrInvalidInput when memberID is malformed.
func snapshotsDir(dataDir, memberID string) (string, error) {
	memberDir, err := MemberDir(dataDir, memberID)
	if err != nil {
		return "", err
	}
	return filepath.Join(memberDir, "snapshots"), nil
}

// snapshotNumber returns the number of a snapshot file such as "snap_3.json".
// The boolean is false for folders and for any other name.
func snapshotNumber(entry fs.DirEntry) (int64, bool) {
	name := entry.Name()
	if entry.IsDir() || !strings.HasSuffix(name, snapshotFileExt) {
		return 0, false
	}
	return model.ParseSnapshotID(strings.TrimSuffix(name, snapshotFileExt))
}

// nextSnapshotNumber returns the highest snapshot number in dir plus one, or 1
// when dir has no snapshot.
func nextSnapshotNumber(dir string) (int64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, fmt.Errorf("reading snapshots folder: %w", err)
	}
	var highest int64
	for _, entry := range entries {
		if n, ok := snapshotNumber(entry); ok && n > highest {
			highest = n
		}
	}
	return highest + 1, nil
}

// summarize builds the summary of a snapshot.
func summarize(snap model.Snapshot) model.SnapshotSummary {
	var total int64
	for _, file := range snap.Files {
		total += file.Size
	}
	return model.SnapshotSummary{
		ID:         snap.ID,
		FolderName: snap.FolderName,
		Label:      snap.Label,
		CreatedAt:  snap.CreatedAt,
		FileCount:  len(snap.Files),
		TotalSize:  total,
	}
}

// readSnapshot reads and decodes the snapshot file at path. A missing file
// returns an error that satisfies errors.Is(err, os.ErrNotExist). A nil file
// list becomes an empty one.
func readSnapshot(path string) (model.Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return model.Snapshot{}, err
	}
	var snap model.Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return model.Snapshot{}, fmt.Errorf("decoding snapshot: %w", err)
	}
	if snap.Files == nil {
		snap.Files = []model.FileEntry{}
	}
	return snap, nil
}

// snapshotFilePath returns the path of one snapshot file. It returns
// model.ErrInvalidInput when memberID or snapshotID is malformed.
func snapshotFilePath(dataDir, memberID, snapshotID string) (string, error) {
	dir, err := snapshotsDir(dataDir, memberID)
	if err != nil {
		return "", err
	}
	if !model.ValidSnapshotID(snapshotID) {
		return "", fmt.Errorf("snapshot ID: %w", model.ErrInvalidInput)
	}
	return filepath.Join(dir, snapshotID+snapshotFileExt), nil
}

// Create validates and stores a new snapshot and returns its summary. It returns
// model.ErrInvalidInput for invalid fields and model.ErrMissingBlobs when the
// member does not have every blob the snapshot cites.
func (s *Snapshots) Create(ctx context.Context, memberID, folderName, label string, files []model.FileEntry) (model.SnapshotSummary, error) {
	if err := ctx.Err(); err != nil {
		return model.SnapshotSummary{}, err
	}

	dir, err := snapshotsDir(s.dataDir, memberID)
	if err != nil {
		return model.SnapshotSummary{}, fmt.Errorf("getting snapshots folder: %w", err)
	}

	if !model.ValidFolderName(folderName) {
		return model.SnapshotSummary{}, fmt.Errorf("validating folder name: %w", model.ErrInvalidInput)
	}
	if !model.ValidLabel(label) {
		return model.SnapshotSummary{}, fmt.Errorf("validating label: %w", model.ErrInvalidInput)
	}
	if err := model.ValidateFiles(files); err != nil {
		return model.SnapshotSummary{}, fmt.Errorf("validating files: %w", err)
	}

	hashes := make([]string, len(files))
	for i, file := range files {
		hashes[i] = file.Hash
	}
	// Checked before taking the lock, so the lock is held for a short time.
	missing, err := s.blobs.Missing(ctx, memberID, hashes)
	if err != nil {
		return model.SnapshotSummary{}, fmt.Errorf("checking blobs: %w", err)
	}
	if len(missing) > 0 {
		return model.SnapshotSummary{}, fmt.Errorf("%d blobs are missing: %w", len(missing), model.ErrMissingBlobs)
	}

	// Copy the list, so the caller cannot change the snapshot later and a nil
	// list is saved as [] instead of null. Times are always saved in UTC.
	stored := append([]model.FileEntry{}, files...)
	for i := range stored {
		stored[i].ModTime = stored[i].ModTime.UTC()
	}

	// Picking the number and writing the file must happen together, so two
	// snapshots never get the same number.
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := ensureDir(dir); err != nil {
		return model.SnapshotSummary{}, fmt.Errorf("creating snapshots folder: %w", err)
	}
	number, err := nextSnapshotNumber(dir)
	if err != nil {
		return model.SnapshotSummary{}, err
	}

	snap := model.Snapshot{
		ID:         model.FormatSnapshotID(number),
		FolderName: folderName,
		Label:      label,
		CreatedAt:  time.Now().UTC().Truncate(time.Second),
		Files:      stored,
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return model.SnapshotSummary{}, fmt.Errorf("encoding snapshot: %w", err)
	}
	if err := WriteFileAtomic(filepath.Join(dir, snap.ID+snapshotFileExt), data, 0o600); err != nil {
		return model.SnapshotSummary{}, fmt.Errorf("writing snapshot: %w", err)
	}

	slog.Info("snapshot created", "member_id", memberID, "snapshot_id", snap.ID)
	return summarize(snap), nil
}

// Get returns one snapshot with its file list. It returns model.ErrInvalidInput
// for a malformed ID and model.ErrNotFound when the member has no such snapshot.
func (s *Snapshots) Get(ctx context.Context, memberID, snapshotID string) (model.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return model.Snapshot{}, err
	}
	path, err := snapshotFilePath(s.dataDir, memberID, snapshotID)
	if err != nil {
		return model.Snapshot{}, fmt.Errorf("getting snapshot path: %w", err)
	}
	snap, err := readSnapshot(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return model.Snapshot{}, fmt.Errorf("snapshot %s: %w", snapshotID, model.ErrNotFound)
		}
		return model.Snapshot{}, fmt.Errorf("reading snapshot %s: %w", snapshotID, err)
	}
	return snap, nil
}

// List returns the member's snapshots, newest first. A non-empty folder keeps
// only the snapshots of that exact folder name. It never returns nil without an error.
func (s *Snapshots) List(ctx context.Context, memberID, folder string) ([]model.SnapshotSummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := snapshotsDir(s.dataDir, memberID)
	if err != nil {
		return nil, fmt.Errorf("getting snapshots folder: %w", err)
	}

	summaries := []model.SnapshotSummary{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return summaries, nil
		}
		return nil, fmt.Errorf("reading snapshots folder: %w", err)
	}

	// Sort by number, not by name: snap_10 must come before snap_9.
	var numbers []int64
	for _, entry := range entries {
		if n, ok := snapshotNumber(entry); ok {
			numbers = append(numbers, n)
		}
	}
	sort.Slice(numbers, func(i, j int) bool { return numbers[i] > numbers[j] })

	for _, n := range numbers {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := model.FormatSnapshotID(n) + snapshotFileExt
		snap, err := readSnapshot(filepath.Join(dir, name))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue // deleted after the folder was read
			}
			return nil, fmt.Errorf("reading %s: %w", name, err)
		}
		if folder != "" && snap.FolderName != folder {
			continue
		}
		summaries = append(summaries, summarize(snap))
	}
	return summaries, nil
}

// Delete removes the record of a snapshot. The blobs stay on disk. It returns
// model.ErrNotFound when the member has no such snapshot.
func (s *Snapshots) Delete(ctx context.Context, memberID, snapshotID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := snapshotFilePath(s.dataDir, memberID, snapshotID)
	if err != nil {
		return fmt.Errorf("getting snapshot path: %w", err)
	}
	// Deleting one file is a single operation, so it does not need the lock.
	if err := os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("snapshot %s: %w", snapshotID, model.ErrNotFound)
		}
		return fmt.Errorf("removing snapshot %s: %w", snapshotID, err)
	}
	slog.Info("snapshot deleted", "member_id", memberID, "snapshot_id", snapshotID)
	return nil
}
