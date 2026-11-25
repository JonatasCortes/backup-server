package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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

// snapshotsPath returns the snapshots folder of a member inside dir.
func snapshotsPath(dir, memberID string) string {
	return filepath.Join(dir, "members", memberID, "snapshots")
}

// snapshotNames returns the names inside the snapshots folder of a member (none
// when the folder does not exist).
func snapshotNames(t *testing.T, dir, memberID string) []string {
	t.Helper()
	entries, err := os.ReadDir(snapshotsPath(dir, memberID))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reading snapshots folder: %v", err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// writeSnapshotsFile writes a file straight into the snapshots folder of memberA.
func writeSnapshotsFile(t *testing.T, dir, name, content string) {
	t.Helper()
	folder := snapshotsPath(dir, testMemberA)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatalf("creating snapshots folder: %v", err)
	}
	if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
		t.Fatalf("writing %s: %v", name, err)
	}
}

// wantNothingWritten fails the test when memberA has anything in its snapshots folder.
func wantNothingWritten(t *testing.T, dir string) {
	t.Helper()
	if names := snapshotNames(t, dir, testMemberA); len(names) != 0 {
		t.Errorf("snapshots folder has %v, want nothing written", names)
	}
}

// wantErr fails the test when err does not match target.
func wantErr(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Errorf("error = %v, want %v", err, target)
	}
}

// mustCreate creates a snapshot and fails the test on error.
func mustCreate(t *testing.T, s *Snapshots, memberID, folder, label string, files []model.FileEntry) model.SnapshotSummary {
	t.Helper()
	summary, err := s.Create(context.Background(), memberID, folder, label, files)
	if err != nil {
		t.Fatalf("Create() failed: %v", err)
	}
	return summary
}

// mustGet reads a snapshot and fails the test on error.
func mustGet(t *testing.T, s *Snapshots, memberID, id string) model.Snapshot {
	t.Helper()
	snap, err := s.Get(context.Background(), memberID, id)
	if err != nil {
		t.Fatalf("Get(%q) failed: %v", id, err)
	}
	return snap
}

// createMany creates count snapshots of memberA with the default files.
func createMany(t *testing.T, s *Snapshots, count int) {
	t.Helper()
	for i := 0; i < count; i++ {
		mustCreate(t, s, testMemberA, "Projetos", "", snapshotTestFiles())
	}
}

// snapshotIDs returns the IDs of the summaries, separated by commas.
func snapshotIDs(list []model.SnapshotSummary) string {
	ids := make([]string, len(list))
	for i, summary := range list {
		ids[i] = summary.ID
	}
	return strings.Join(ids, ",")
}

// badSnapshotCases are the IDs that Get and Delete must refuse. Snapshot snap_1
// belongs to memberA, so memberB asking for it gets "not found".
func badSnapshotCases() []struct {
	name, memberID, id string
	want               error
} {
	return []struct {
		name, memberID, id string
		want               error
	}{
		{"unknown ID", testMemberA, "snap_99", model.ErrNotFound},
		{"other member", testMemberB, "snap_1", model.ErrNotFound},
		{"zero", testMemberA, "snap_0", model.ErrInvalidInput},
		{"leading zero", testMemberA, "snap_01", model.ErrInvalidInput},
		{"no prefix", testMemberA, "x", model.ErrInvalidInput},
		{"empty", testMemberA, "", model.ErrInvalidInput},
	}
}

func TestSnapshotsCreate(t *testing.T) {
	s, checker, dir := newTestSnapshots(t)
	files := snapshotTestFiles()

	first := mustCreate(t, s, testMemberA, "Projetos", "Entrega", files)
	if first.ID != "snap_1" || first.FileCount != 2 || first.TotalSize != 9 {
		t.Errorf("summary = %+v, want snap_1 with 2 files and 9 bytes", first)
	}
	if first.CreatedAt.IsZero() || first.CreatedAt.Location() != time.UTC {
		t.Errorf("CreatedAt = %v, want a non-zero time in UTC", first.CreatedAt)
	}
	info, err := os.Stat(filepath.Join(snapshotsPath(dir, testMemberA), "snap_1.json"))
	if err != nil {
		t.Fatalf("snapshot file was not created: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("file permission = %v, want 0600", info.Mode().Perm())
	}

	if second := mustCreate(t, s, testMemberA, "Projetos", "", files); second.ID != "snap_2" {
		t.Errorf("second ID = %q, want snap_2", second.ID)
	}
	if want := snapshotTestHashA + "," + snapshotTestHashB; checker.memberID != testMemberA || strings.Join(checker.hashes, ",") != want {
		t.Errorf("checker got %q and %v, want %q and %q", checker.memberID, checker.hashes, testMemberA, want)
	}

	got := mustGet(t, s, testMemberA, "snap_1")
	if got.FolderName != "Projetos" || got.Label != "Entrega" || !got.CreatedAt.Equal(first.CreatedAt) || len(got.Files) != 2 {
		t.Fatalf("Get() = %+v, want the snapshot that was created", got)
	}
	for i, want := range files {
		if g := got.Files[i]; g.Path != want.Path || g.Size != want.Size || g.Hash != want.Hash || !g.ModTime.Equal(want.ModTime) {
			t.Errorf("file %d = %+v, want %+v", i, g, want)
		}
	}
}

func TestSnapshotsCreateFileList(t *testing.T) {
	for name, files := range map[string][]model.FileEntry{"nil files": nil, "empty files": {}} {
		t.Run(name, func(t *testing.T) {
			s, _, dir := newTestSnapshots(t)
			mustCreate(t, s, testMemberA, "Projetos", "", files)

			data, err := os.ReadFile(filepath.Join(snapshotsPath(dir, testMemberA), "snap_1.json"))
			if err != nil || !strings.Contains(string(data), `"files":[]`) {
				t.Errorf("file content = %s (error %v), want \"files\":[]", data, err)
			}
			if got := mustGet(t, s, testMemberA, "snap_1"); got.Files == nil || len(got.Files) != 0 {
				t.Errorf("Get().Files = %#v, want an empty list that is not nil", got.Files)
			}
		})
	}

	t.Run("dates in UTC", func(t *testing.T) {
		s, _, dir := newTestSnapshots(t)
		zone := time.FixedZone("BRT", -3*60*60)
		files := snapshotTestFiles()
		files[0].ModTime = time.Date(2026, 10, 15, 7, 30, 0, 0, zone)
		mustCreate(t, s, testMemberA, "Projetos", "", files)

		data, _ := os.ReadFile(filepath.Join(snapshotsPath(dir, testMemberA), "snap_1.json"))
		if !strings.Contains(string(data), `"mod_time":"2026-10-15T10:30:00Z"`) {
			t.Errorf("file content = %s, want mod_time in UTC", data)
		}
		got := mustGet(t, s, testMemberA, "snap_1").Files[0].ModTime
		if want := time.Date(2026, 10, 15, 10, 30, 0, 0, time.UTC); !got.Equal(want) || got.Location() != time.UTC {
			t.Errorf("ModTime = %v, want %v in UTC", got, want)
		}
		if files[0].ModTime.Location() != zone {
			t.Error("Create changed the list it received")
		}
	})
}

func TestSnapshotsCreateInvalidInput(t *testing.T) {
	badPath := snapshotTestFiles()
	badPath[0].Path = "../x"
	zeroTime := snapshotTestFiles()
	zeroTime[0].ModTime = time.Time{}

	tests := []struct {
		name, memberID, folder, label string
		files                         []model.FileEntry
	}{
		{"empty folder name", testMemberA, "", "", snapshotTestFiles()},
		{"label with control character", testMemberA, "Projetos", "a\nb", snapshotTestFiles()},
		{"path with ..", testMemberA, "Projetos", "", badPath},
		{"zero mod_time", testMemberA, "Projetos", "", zeroTime},
		{"malformed member ID", "../../etc", "Projetos", "", snapshotTestFiles()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _, dir := newTestSnapshots(t)
			_, err := s.Create(context.Background(), tt.memberID, tt.folder, tt.label, tt.files)
			wantErr(t, err, model.ErrInvalidInput)
			wantNothingWritten(t, dir)
		})
	}
}

func TestSnapshotsCreateFailures(t *testing.T) {
	ctx := context.Background()
	files := snapshotTestFiles()

	t.Run("missing blobs do not spend the number", func(t *testing.T) {
		s, checker, dir := newTestSnapshots(t)
		delete(checker.existing, snapshotTestHashB)
		_, err := s.Create(ctx, testMemberA, "Projetos", "", files)
		wantErr(t, err, model.ErrMissingBlobs)
		wantNothingWritten(t, dir)

		checker.existing[snapshotTestHashB] = true
		if got := mustCreate(t, s, testMemberA, "Projetos", "", files); got.ID != "snap_1" {
			t.Errorf("ID = %q, want snap_1", got.ID)
		}
	})

	t.Run("blob checker error", func(t *testing.T) {
		s, checker, dir := newTestSnapshots(t)
		checker.err = errors.New("checker failed")
		_, err := s.Create(ctx, testMemberA, "Projetos", "", files)
		wantErr(t, err, checker.err)
		wantNothingWritten(t, dir)
	})

	t.Run("canceled context", func(t *testing.T) {
		s, _, dir := newTestSnapshots(t)
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		_, err := s.Create(canceled, testMemberA, "Projetos", "", files)
		wantErr(t, err, context.Canceled)
		wantNothingWritten(t, dir)
	})

	t.Run("member folder does not exist", func(t *testing.T) {
		dir := t.TempDir()
		s := NewSnapshots(dir, newFakeBlobChecker(snapshotTestHashA, snapshotTestHashB))
		if _, err := s.Create(ctx, testMemberA, "Projetos", "", files); err == nil {
			t.Error("Create() error = nil, want an error")
		}
		memberDir, _ := MemberDir(dir, testMemberA)
		if _, err := os.Stat(memberDir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("member folder was created (stat error = %v)", err)
		}
	})
}

func TestSnapshotsCreateNumbering(t *testing.T) {
	t.Run("new instance continues the numbering", func(t *testing.T) {
		s, checker, dir := newTestSnapshots(t)
		createMany(t, s, 2)
		again := NewSnapshots(dir, checker)
		if got := mustCreate(t, again, testMemberA, "Projetos", "", snapshotTestFiles()); got.ID != "snap_3" {
			t.Errorf("ID = %q, want snap_3", got.ID)
		}
	})

	t.Run("deleting the first one keeps the next number", func(t *testing.T) {
		s, _, _ := newTestSnapshots(t)
		createMany(t, s, 2)
		if err := s.Delete(context.Background(), testMemberA, "snap_1"); err != nil {
			t.Fatalf("Delete() failed: %v", err)
		}
		if got := mustCreate(t, s, testMemberA, "Projetos", "", snapshotTestFiles()); got.ID != "snap_3" {
			t.Errorf("ID = %q, want snap_3", got.ID)
		}
	})
}

func TestSnapshotsGet(t *testing.T) {
	s, _, dir := newTestSnapshots(t)
	createMany(t, s, 1)

	if got := mustGet(t, s, testMemberA, "snap_1"); got.ID != "snap_1" || got.FolderName != "Projetos" || len(got.Files) != 2 {
		t.Errorf("Get() = %+v, want snap_1 of Projetos with 2 files", got)
	}
	for _, tt := range badSnapshotCases() {
		t.Run(tt.name, func(t *testing.T) {
			_, err := s.Get(context.Background(), tt.memberID, tt.id)
			wantErr(t, err, tt.want)
		})
	}

	writeSnapshotsFile(t, dir, "snap_5.json", "{broken")
	if _, err := s.Get(context.Background(), testMemberA, "snap_5"); err == nil || errors.Is(err, model.ErrNotFound) {
		t.Errorf("Get() with broken JSON error = %v, want an error that is not ErrNotFound", err)
	}
}

func TestSnapshotsDelete(t *testing.T) {
	ctx := context.Background()
	s, checker, _ := newTestSnapshots(t)
	createMany(t, s, 2)

	for _, tt := range badSnapshotCases() {
		t.Run(tt.name, func(t *testing.T) {
			wantErr(t, s.Delete(ctx, tt.memberID, tt.id), tt.want)
		})
	}
	// The attempt of memberB must not have removed the snapshot of memberA.
	mustGet(t, s, testMemberA, "snap_1")

	callsBefore := checker.calls
	if err := s.Delete(ctx, testMemberA, "snap_1"); err != nil {
		t.Fatalf("Delete() failed: %v", err)
	}
	if _, err := s.Get(ctx, testMemberA, "snap_1"); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("Get(snap_1) after Delete error = %v, want ErrNotFound", err)
	}
	mustGet(t, s, testMemberA, "snap_2")
	if checker.calls != callsBefore {
		t.Error("Delete called the BlobChecker")
	}
}

func TestSnapshotsList(t *testing.T) {
	ctx := context.Background()

	t.Run("no snapshots", func(t *testing.T) {
		s, _, _ := newTestSnapshots(t)
		if list, err := s.List(ctx, testMemberA, ""); err != nil || list == nil || len(list) != 0 {
			t.Errorf("List() = %#v, %v, want an empty list that is not nil", list, err)
		}
	})

	t.Run("newest first and folder filter", func(t *testing.T) {
		s, _, _ := newTestSnapshots(t)
		files := snapshotTestFiles()
		mustCreate(t, s, testMemberA, "A", "", files)
		mustCreate(t, s, testMemberA, "B", "", files[:1])
		mustCreate(t, s, testMemberA, "A", "", files)

		list, err := s.List(ctx, testMemberA, "")
		if err != nil || snapshotIDs(list) != "snap_3,snap_2,snap_1" {
			t.Fatalf("List() = %v, %v, want snap_3,snap_2,snap_1", snapshotIDs(list), err)
		}
		if list[0].FileCount != 2 || list[0].TotalSize != 9 || list[1].FileCount != 1 || list[1].TotalSize != 4 {
			t.Errorf("summaries = %+v, want 2 files/9 bytes and 1 file/4 bytes", list)
		}

		tests := []struct{ folder, want string }{
			{"A", "snap_3,snap_1"},
			{"a", ""},
			{"Unknown", ""},
		}
		for _, tt := range tests {
			got, err := s.List(ctx, testMemberA, tt.folder)
			if err != nil || got == nil || snapshotIDs(got) != tt.want {
				t.Errorf("List(%q) = %#v, %v, want %q (never nil)", tt.folder, got, err, tt.want)
			}
		}
	})

	t.Run("numeric order", func(t *testing.T) {
		s, _, _ := newTestSnapshots(t)
		createMany(t, s, 11)
		var want []string
		for n := int64(11); n >= 1; n-- {
			want = append(want, model.FormatSnapshotID(n))
		}
		list, err := s.List(ctx, testMemberA, "")
		if err != nil || snapshotIDs(list) != strings.Join(want, ",") {
			t.Errorf("List() = %v, %v, want %v", snapshotIDs(list), err, want)
		}
	})

	t.Run("ignores other entries", func(t *testing.T) {
		s, _, dir := newTestSnapshots(t)
		createMany(t, s, 1)
		writeSnapshotsFile(t, dir, "notas.txt", "x")
		writeSnapshotsFile(t, dir, "snap_9.json.tmp-1", "x")
		if list, err := s.List(ctx, testMemberA, ""); err != nil || snapshotIDs(list) != "snap_1" {
			t.Errorf("List() = %v, %v, want only snap_1", snapshotIDs(list), err)
		}
	})

	t.Run("members do not see each other", func(t *testing.T) {
		s, _, dir := newTestSnapshots(t)
		newTestMember(t, dir, testMemberB)
		createMany(t, s, 1)
		mustCreate(t, s, testMemberB, "Projetos", "", snapshotTestFiles())
		mustCreate(t, s, testMemberB, "Projetos", "", snapshotTestFiles())

		if list, err := s.List(ctx, testMemberA, ""); err != nil || snapshotIDs(list) != "snap_1" {
			t.Errorf("List() of memberA = %v, %v, want only snap_1", snapshotIDs(list), err)
		}
		_, err := s.List(ctx, "../../etc", "")
		wantErr(t, err, model.ErrInvalidInput)
	})

	t.Run("broken JSON", func(t *testing.T) {
		s, _, dir := newTestSnapshots(t)
		createMany(t, s, 1)
		writeSnapshotsFile(t, dir, "snap_2.json", "{broken")
		if _, err := s.List(ctx, testMemberA, ""); err == nil {
			t.Error("List() error = nil, want an error")
		}
	})
}

func TestSnapshotsConcurrentCreate(t *testing.T) {
	s, _, dir := newTestSnapshots(t)
	const count = 20

	var wg sync.WaitGroup
	var mu sync.Mutex
	ids := make(map[string]bool)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			summary, err := s.Create(context.Background(), testMemberA, "Projetos", "", snapshotTestFiles())
			if err != nil {
				t.Errorf("Create() failed: %v", err)
				return
			}
			mu.Lock()
			ids[summary.ID] = true
			mu.Unlock()
		}()
	}
	wg.Wait()

	for n := int64(1); n <= count; n++ {
		if id := model.FormatSnapshotID(n); !ids[id] {
			t.Errorf("ID %s was not returned (got %d different IDs)", id, len(ids))
		}
	}
	if names := snapshotNames(t, dir, testMemberA); len(names) != count {
		t.Errorf("snapshots folder has %d files, want %d", len(names), count)
	}
}
