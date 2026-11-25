package storage

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"backup-server/model"
)

// fakeBlobChecker is an in-memory BlobChecker. It reports as missing every hash
// that is not in existing, in the order received, and records what it was asked.
type fakeBlobChecker struct {
	mu       sync.Mutex
	existing map[string]bool
	err      error
	calls    int
	memberID string
	hashes   []string
}

// newFakeBlobChecker returns a fakeBlobChecker where the given hashes exist.
func newFakeBlobChecker(existing ...string) *fakeBlobChecker {
	set := make(map[string]bool, len(existing))
	for _, hash := range existing {
		set[hash] = true
	}
	return &fakeBlobChecker{existing: set}
}

func (f *fakeBlobChecker) Missing(ctx context.Context, memberID string, hashes []string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.memberID = memberID
	f.hashes = append([]string(nil), hashes...)
	if f.err != nil {
		return nil, f.err
	}
	missing := []string{}
	for _, hash := range hashes {
		if !f.existing[hash] {
			missing = append(missing, hash)
		}
	}
	return missing, nil
}

// Hashes of the files built by snapshotTestFiles.
var (
	snapshotTestHashA = strings.Repeat("a", 64)
	snapshotTestHashB = strings.Repeat("b", 64)
)

// snapshotTestFiles returns two valid file entries (sizes 4 and 5).
func snapshotTestFiles() []model.FileEntry {
	modTime := time.Date(2026, 10, 15, 10, 30, 0, 0, time.UTC)
	return []model.FileEntry{
		{Path: "docs/trabalho.txt", Size: 4, ModTime: modTime, Hash: snapshotTestHashA},
		{Path: "notas.txt", Size: 5, ModTime: modTime, Hash: snapshotTestHashB},
	}
}

// newTestSnapshots returns a Snapshots over a new data folder where memberA
// exists, together with its fake BlobChecker (where both test hashes exist).
func newTestSnapshots(t *testing.T) (*Snapshots, *fakeBlobChecker, string) {
	t.Helper()
	dir := t.TempDir()
	newTestMember(t, dir, testMemberA)
	checker := newFakeBlobChecker(snapshotTestHashA, snapshotTestHashB)
	return NewSnapshots(dir, checker), checker, dir
}

func TestSnapshotsCreate(t *testing.T) {
	t.Skip("TODO: first and second snapshot (snap_1, snap_2), summary fields, file 0600, checker received member and hashes, Get round trip, files nil/empty saved as [], ModTime saved in UTC, caller changing files afterwards does not change the snapshot")
}

func TestSnapshotsCreateInvalidInput(t *testing.T) {
	t.Skip("TODO: table test (bad folder name, bad label, path ../x, zero ModTime, malformed member ID) -> ErrInvalidInput and nothing written")
}

func TestSnapshotsCreateFailures(t *testing.T) {
	t.Skip("TODO: missing blobs -> ErrMissingBlobs, checker error, canceled context, missing member folder (not created); nothing written and the number is not spent")
}

func TestSnapshotsCreateNumbering(t *testing.T) {
	t.Skip("TODO: new instance over the same folder continues at snap_3; deleting snap_1 of 1 and 2 then creating gives snap_3")
}

func TestSnapshotsGet(t *testing.T) {
	t.Skip("TODO: existing snapshot; snap_99 and another member's snapshot -> ErrNotFound; malformed IDs -> ErrInvalidInput; broken JSON -> error that is not ErrNotFound")
}

func TestSnapshotsList(t *testing.T) {
	t.Skip("TODO: empty list (non-nil); newest first in numeric order (snap_10 before snap_9) with FileCount and TotalSize; exact folder filter; ignores other files; hides other members; broken JSON -> error")
}

func TestSnapshotsDelete(t *testing.T) {
	t.Skip("TODO: removes only that snapshot and does not call the BlobChecker; missing or other member's snapshot -> ErrNotFound (the other stays); malformed IDs -> ErrInvalidInput")
}

func TestSnapshotsConcurrentCreate(t *testing.T) {
	t.Skip("TODO: 20 goroutines create snapshots for the same member; IDs snap_1..snap_20 are all different and 20 files exist (run with -race)")
}
