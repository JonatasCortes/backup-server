package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	"backup-server/model"
)

const (
	blobsHashTest  = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	blobsHashEmpty = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

func newBlobsStorage(t *testing.T) (*Blobs, string) {
	t.Helper()
	dir := t.TempDir()
	newTestMember(t, dir, testMemberA)
	b, err := NewBlobs(dir)
	if err != nil {
		t.Fatalf("NewBlobs: %v", err)
	}
	return b, dir
}

func blobsMemberDir(t *testing.T, dataDir, memberID string) string {
	t.Helper()
	dir, err := MemberDir(dataDir, memberID)
	if err != nil {
		t.Fatalf("MemberDir(%q): %v", memberID, err)
	}
	return dir
}

func blobsListFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == root && errors.Is(err, fs.ErrNotExist) {
				return filepath.SkipDir
			}
			return err
		}
		if !d.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("listing %s: %v", root, err)
	}
	return files
}

func blobsRead(t *testing.T, b *Blobs, memberID, hash string) ([]byte, int64) {
	t.Helper()
	rc, size, err := b.Open(context.Background(), memberID, hash)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer rc.Close()
	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("reading blob: %v", err)
	}
	return got, size
}

func assertBlobsDirEmpty(t *testing.T, dataDir, memberID string) {
	t.Helper()
	if files := blobsListFiles(t, filepath.Join(blobsMemberDir(t, dataDir, memberID), "blobs")); len(files) != 0 {
		t.Errorf("blobs/ should be empty, found %v", files)
	}
}

func assertBlobsTmpEmpty(t *testing.T, dataDir, memberID string) {
	t.Helper()
	if files := blobsListFiles(t, filepath.Join(blobsMemberDir(t, dataDir, memberID), "tmp")); len(files) != 0 {
		t.Errorf("tmp/ should be empty, found %v", files)
	}
}

func assertBlobMissing(t *testing.T, b *Blobs, memberID, hash string) {
	t.Helper()
	missing, err := b.Missing(context.Background(), memberID, []string{hash})
	if err != nil {
		t.Fatalf("Missing: %v", err)
	}
	if len(missing) != 1 || missing[0] != hash {
		t.Errorf("Missing = %v, want [%s]", missing, hash)
	}
}

func blobsHashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

type blobsCountingReader struct {
	r io.Reader
	n int
}

func (c *blobsCountingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

type blobsPatternReader struct {
	remaining int64
	offset    int64
}

func newBlobsPatternReader(size int64) *blobsPatternReader {
	return &blobsPatternReader{remaining: size}
}

func (p *blobsPatternReader) Read(buf []byte) (int, error) {
	if p.remaining == 0 {
		return 0, io.EOF
	}
	n := int64(len(buf))
	if n > p.remaining {
		n = p.remaining
	}
	for i := int64(0); i < n; i++ {
		buf[i] = byte((p.offset + i) * 31)
	}
	p.offset += n
	p.remaining -= n
	return int(n), nil
}

// blobsCancelingReader cancels the context on its first Read and then keeps
// delivering data forever, simulating a client that gives up mid-upload.
type blobsCancelingReader struct {
	cancel context.CancelFunc
	calls  int
}

func (c *blobsCancelingReader) Read(p []byte) (int, error) {
	c.calls++
	if c.calls == 1 {
		c.cancel()
	}
	return copy(p, "partial content"), nil
}

func TestBlobsPutOpen(t *testing.T) {
	b, _ := newBlobsStorage(t)

	if err := b.Put(context.Background(), testMemberA, blobsHashTest, strings.NewReader("test")); err != nil {
		t.Fatalf("Put: %v", err)
	}

	got, size := blobsRead(t, b, testMemberA, blobsHashTest)
	if string(got) != "test" {
		t.Errorf("content = %q, want %q", got, "test")
	}
	if size != 4 {
		t.Errorf("size = %d, want 4", size)
	}
}

func TestBlobsPutFileLocation(t *testing.T) {
	b, dir := newBlobsStorage(t)

	if err := b.Put(context.Background(), testMemberA, blobsHashTest, strings.NewReader("test")); err != nil {
		t.Fatalf("Put: %v", err)
	}

	path := filepath.Join(blobsMemberDir(t, dir, testMemberA), "blobs", "9f", blobsHashTest)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("blob file not found at %s: %v", path, err)
	}

	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("permission = %o, want 600", perm)
		}
	}
}

func TestBlobsPutEmpty(t *testing.T) {
	b, _ := newBlobsStorage(t)

	if err := b.Put(context.Background(), testMemberA, blobsHashEmpty, strings.NewReader("")); err != nil {
		t.Fatalf("Put: %v", err)
	}

	got, size := blobsRead(t, b, testMemberA, blobsHashEmpty)
	if len(got) != 0 || size != 0 {
		t.Errorf("got %d bytes, size %d; want empty", len(got), size)
	}
}

func TestBlobsPutLarge(t *testing.T) {
	const total = 20 << 20 // 20 MiB

	h := sha256.New()
	if _, err := io.Copy(h, newBlobsPatternReader(total)); err != nil {
		t.Fatal(err)
	}
	hash := hex.EncodeToString(h.Sum(nil))

	b, _ := newBlobsStorage(t)
	if err := b.Put(context.Background(), testMemberA, hash, newBlobsPatternReader(total)); err != nil {
		t.Fatalf("Put: %v", err)
	}

	rc, size, err := b.Open(context.Background(), testMemberA, hash)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer rc.Close()
	if size != total {
		t.Errorf("size = %d, want %d", size, total)
	}

	// Read it back and check that the stored content hashes to the same value.
	h2 := sha256.New()
	n, err := io.Copy(h2, rc)
	if err != nil {
		t.Fatalf("reading blob: %v", err)
	}
	if n != total {
		t.Errorf("read %d bytes, want %d", n, total)
	}
	if got := hex.EncodeToString(h2.Sum(nil)); got != hash {
		t.Errorf("stored content hash = %s, want %s", got, hash)
	}
}

func TestBlobsPutWrongHash(t *testing.T) {
	b, dir := newBlobsStorage(t)

	err := b.Put(context.Background(), testMemberA, blobsHashTest, strings.NewReader("hello"))
	if !errors.Is(err, model.ErrInvalidHash) {
		t.Fatalf("err = %v, want model.ErrInvalidHash", err)
	}

	assertBlobsDirEmpty(t, dir, testMemberA)
	assertBlobsTmpEmpty(t, dir, testMemberA)
	assertBlobMissing(t, b, testMemberA, blobsHashTest)
}

func TestBlobsPutMalformedInput(t *testing.T) {
	tests := []struct {
		name     string
		memberID string
		hash     string
	}{
		{"short hash", testMemberA, blobsHashTest[:10]},
		{"uppercase hash", testMemberA, strings.ToUpper(blobsHashTest)},
		{"empty hash", testMemberA, ""},
		{"malformed member id", "not-a-member", blobsHashTest},
		{"path traversal member id", "../outside", blobsHashTest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, _ := newBlobsStorage(t)
			r := &blobsCountingReader{r: strings.NewReader("test")}

			err := b.Put(context.Background(), tt.memberID, tt.hash, r)
			if !errors.Is(err, model.ErrInvalidInput) {
				t.Errorf("err = %v, want model.ErrInvalidInput", err)
			}
			if r.n != 0 {
				t.Errorf("reader was read (%d bytes), want 0", r.n)
			}
		})
	}
}

func TestBlobsPutFailingReader(t *testing.T) {
	b, dir := newBlobsStorage(t)
	errBoom := errors.New("boom")

	r := io.MultiReader(strings.NewReader("par"), iotest.ErrReader(errBoom))
	err := b.Put(context.Background(), testMemberA, blobsHashTest, r)
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want it to wrap %v", err, errBoom)
	}

	assertBlobsTmpEmpty(t, dir, testMemberA)
	assertBlobsDirEmpty(t, dir, testMemberA)
	assertBlobMissing(t, b, testMemberA, blobsHashTest)
}

func TestBlobsPutCanceledContext(t *testing.T) {
	b, dir := newBlobsStorage(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := b.Put(ctx, testMemberA, blobsHashTest, strings.NewReader("test"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}

	assertBlobsTmpEmpty(t, dir, testMemberA)
	assertBlobsDirEmpty(t, dir, testMemberA)
	assertBlobMissing(t, b, testMemberA, blobsHashTest)
}

func TestBlobsPutCanceledDuringUpload(t *testing.T) {
	b, dir := newBlobsStorage(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &blobsCancelingReader{cancel: cancel}

	err := b.Put(ctx, testMemberA, blobsHashTest, r)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if r.calls != 1 {
		t.Errorf("source was read %d times, want 1 (copy must stop after the cancellation)", r.calls)
	}

	assertBlobsTmpEmpty(t, dir, testMemberA)
	assertBlobsDirEmpty(t, dir, testMemberA)
	assertBlobMissing(t, b, testMemberA, blobsHashTest)
}

func TestBlobsPutTwice(t *testing.T) {
	b, dir := newBlobsStorage(t)

	for i := 1; i <= 2; i++ {
		if err := b.Put(context.Background(), testMemberA, blobsHashTest, strings.NewReader("test")); err != nil {
			t.Fatalf("Put #%d: %v", i, err)
		}
	}

	prefixDir := filepath.Join(blobsMemberDir(t, dir, testMemberA), "blobs", "9f")
	if files := blobsListFiles(t, prefixDir); len(files) != 1 {
		t.Errorf("found %d files in %s, want 1: %v", len(files), prefixDir, files)
	}
	assertBlobsTmpEmpty(t, dir, testMemberA)

	got, _ := blobsRead(t, b, testMemberA, blobsHashTest)
	if string(got) != "test" {
		t.Errorf("content = %q, want %q", got, "test")
	}
}

func TestBlobsPutMemberFolderMissing(t *testing.T) {
	dir := t.TempDir()
	b, err := NewBlobs(dir)
	if err != nil {
		t.Fatalf("NewBlobs: %v", err)
	}

	err = b.Put(context.Background(), testMemberA, blobsHashTest, strings.NewReader("test"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want it to wrap os.ErrNotExist", err)
	}

	if _, err := os.Stat(blobsMemberDir(t, dir, testMemberA)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("member folder should still not exist, Stat err = %v", err)
	}
}

func TestBlobsIsolationBetweenMembers(t *testing.T) {
	b, dir := newBlobsStorage(t)
	newTestMember(t, dir, testMemberB)

	if err := b.Put(context.Background(), testMemberA, blobsHashTest, strings.NewReader("test")); err != nil {
		t.Fatalf("Put: %v", err)
	}

	_, _, err := b.Open(context.Background(), testMemberB, blobsHashTest)
	if !errors.Is(err, model.ErrNotFound) {
		t.Errorf("Open by member B: err = %v, want model.ErrNotFound", err)
	}
	assertBlobMissing(t, b, testMemberB, blobsHashTest)

	got, _ := blobsRead(t, b, testMemberA, blobsHashTest)
	if string(got) != "test" {
		t.Errorf("member A content = %q, want %q", got, "test")
	}
}

func TestBlobsPutConcurrentSameBlob(t *testing.T) {
	b, dir := newBlobsStorage(t)

	const workers = 10
	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- b.Put(context.Background(), testMemberA, blobsHashTest, strings.NewReader("test"))
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Errorf("concurrent Put: %v", err)
		}
	}

	got, size := blobsRead(t, b, testMemberA, blobsHashTest)
	if string(got) != "test" || size != 4 {
		t.Errorf("content = %q, size = %d; want %q, 4", got, size, "test")
	}

	prefixDir := filepath.Join(blobsMemberDir(t, dir, testMemberA), "blobs", "9f")
	if files := blobsListFiles(t, prefixDir); len(files) != 1 {
		t.Errorf("found %d files in %s, want 1: %v", len(files), prefixDir, files)
	}
	assertBlobsTmpEmpty(t, dir, testMemberA)
}

func TestBlobsMissing(t *testing.T) {
	hashA, hashB, hashC := blobsHashOf("a"), blobsHashOf("b"), blobsHashOf("c")

	tests := []struct {
		name   string
		stored []string
		input  []string
		want   []string
	}{
		{"empty list", nil, []string{}, []string{}},
		{"middle one stored", []string{"b"}, []string{hashA, hashB, hashC}, []string{hashA, hashC}},
		{"repeated, none stored", nil, []string{hashA, hashA, hashB}, []string{hashA, hashB}},
		{"repeated, stored", []string{"a"}, []string{hashA, hashA}, []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, _ := newBlobsStorage(t)
			for _, content := range tt.stored {
				if err := b.Put(context.Background(), testMemberA, blobsHashOf(content), strings.NewReader(content)); err != nil {
					t.Fatalf("Put(%q): %v", content, err)
				}
			}

			got, err := b.Missing(context.Background(), testMemberA, tt.input)
			if err != nil {
				t.Fatalf("Missing: %v", err)
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Missing = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestBlobsMissingInvalidHashInTheMiddle(t *testing.T) {
	b, _ := newBlobsStorage(t)

	got, err := b.Missing(context.Background(), testMemberA, []string{blobsHashOf("a"), "not-a-hash", blobsHashOf("c")})
	if !errors.Is(err, model.ErrInvalidInput) {
		t.Errorf("err = %v, want model.ErrInvalidInput", err)
	}
	if got != nil {
		t.Errorf("result = %v, want nil", got)
	}
}

func TestBlobsMissingInvalidMemberID(t *testing.T) {
	tests := []struct {
		name     string
		memberID string
	}{
		{"malformed member id", "not-a-member"},
		{"path traversal member id", "../outside"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, _ := newBlobsStorage(t)

			got, err := b.Missing(context.Background(), tt.memberID, []string{blobsHashTest})
			if !errors.Is(err, model.ErrInvalidInput) {
				t.Errorf("err = %v, want model.ErrInvalidInput", err)
			}
			if got != nil {
				t.Errorf("result = %v, want nil", got)
			}
		})
	}
}

func TestBlobsMissingCanceledContext(t *testing.T) {
	b, _ := newBlobsStorage(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	got, err := b.Missing(ctx, testMemberA, []string{blobsHashTest})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if got != nil {
		t.Errorf("result = %v, want nil", got)
	}
}

func TestBlobsMissingMemberFolderMissing(t *testing.T) {
	b, _ := newBlobsStorage(t)

	hashA, hashB := blobsHashOf("a"), blobsHashOf("b")
	got, err := b.Missing(context.Background(), testMemberB, []string{hashA, hashB, hashA})
	if err != nil {
		t.Fatalf("Missing: %v", err)
	}
	want := []string{hashA, hashB}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Missing = %v, want %v", got, want)
	}
}

func TestBlobsOpenNotFound(t *testing.T) {
	b, _ := newBlobsStorage(t)

	rc, _, err := b.Open(context.Background(), testMemberA, blobsHashTest)
	if rc != nil {
		rc.Close()
	}
	if !errors.Is(err, model.ErrNotFound) {
		t.Errorf("err = %v, want model.ErrNotFound", err)
	}
}

func TestBlobsOpenMalformedInput(t *testing.T) {
	tests := []struct {
		name     string
		memberID string
		hash     string
	}{
		{"short hash", testMemberA, blobsHashTest[:10]},
		{"uppercase hash", testMemberA, strings.ToUpper(blobsHashTest)},
		{"malformed member id", "not-a-member", blobsHashTest},
		{"path traversal member id", "../outside", blobsHashTest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, _ := newBlobsStorage(t)

			rc, _, err := b.Open(context.Background(), tt.memberID, tt.hash)
			if rc != nil {
				rc.Close()
			}
			if !errors.Is(err, model.ErrInvalidInput) {
				t.Errorf("err = %v, want model.ErrInvalidInput", err)
			}
		})
	}
}

func TestBlobsOpenCanceledContext(t *testing.T) {
	b, _ := newBlobsStorage(t)
	if err := b.Put(context.Background(), testMemberA, blobsHashTest, strings.NewReader("test")); err != nil {
		t.Fatalf("Put: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	rc, _, err := b.Open(ctx, testMemberA, blobsHashTest)
	if rc != nil {
		rc.Close()
		t.Error("Open returned a reader, want nil")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestNewBlobsWithoutMembersDir(t *testing.T) {
	dir := t.TempDir()

	if _, err := NewBlobs(dir); err != nil {
		t.Fatalf("NewBlobs: %v", err)
	}
}

func TestNewBlobsRemovesTmpOfEveryMember(t *testing.T) {
	dir := t.TempDir()
	newTestMember(t, dir, testMemberA)
	newTestMember(t, dir, testMemberB)

	b, err := NewBlobs(dir)
	if err != nil {
		t.Fatalf("NewBlobs: %v", err)
	}

	const memberJSON = `{"id":"kept"}`
	for _, id := range []string{testMemberA, testMemberB} {
		if err := b.Put(context.Background(), id, blobsHashTest, strings.NewReader("test")); err != nil {
			t.Fatalf("Put (%s): %v", id, err)
		}
		memberDir := blobsMemberDir(t, dir, id)
		if err := os.WriteFile(filepath.Join(memberDir, "member.json"), []byte(memberJSON), 0o600); err != nil {
			t.Fatal(err)
		}
		// Leftover of an unfinished upload.
		tmpDir := filepath.Join(memberDir, "tmp")
		if err := os.MkdirAll(tmpDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tmpDir, "blob-leftover"), []byte("partial"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	b2, err := NewBlobs(dir)
	if err != nil {
		t.Fatalf("NewBlobs (restart): %v", err)
	}

	for _, id := range []string{testMemberA, testMemberB} {
		memberDir := blobsMemberDir(t, dir, id)

		if _, err := os.Stat(filepath.Join(memberDir, "tmp")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("tmp/ of %s should be gone, Stat err = %v", id, err)
		}

		got, err := os.ReadFile(filepath.Join(memberDir, "member.json"))
		if err != nil || string(got) != memberJSON {
			t.Errorf("member.json of %s changed: %q, err = %v", id, got, err)
		}

		content, size := blobsRead(t, b2, id, blobsHashTest)
		if string(content) != "test" || size != 4 {
			t.Errorf("blob of %s: %q, size %d; want %q, 4", id, content, size, "test")
		}
	}
}

func TestNewBlobsIgnoresLooseFileInMembers(t *testing.T) {
	dir := t.TempDir()
	root := MembersRoot(dir)
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(root, "stray.txt")
	if err := os.WriteFile(stray, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := NewBlobs(dir); err != nil {
		t.Fatalf("NewBlobs: %v", err)
	}
	if _, err := os.Stat(stray); err != nil {
		t.Errorf("loose file should be untouched: %v", err)
	}
}

func TestNewBlobsIgnoresFolderWithInvalidMemberID(t *testing.T) {
	dir := t.TempDir()
	junkTmp := filepath.Join(MembersRoot(dir), "lixo", "tmp")
	if err := os.MkdirAll(junkTmp, 0o700); err != nil {
		t.Fatal(err)
	}
	junkFile := filepath.Join(junkTmp, "arquivo")
	if err := os.WriteFile(junkFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := NewBlobs(dir); err != nil {
		t.Fatalf("NewBlobs: %v", err)
	}
	if _, err := os.Stat(junkFile); err != nil {
		t.Errorf("file inside a folder with an invalid member id should be untouched: %v", err)
	}
}

func TestNewBlobsThenPutRecreatesTmp(t *testing.T) {
	dir := t.TempDir()
	newTestMember(t, dir, testMemberA)

	tmpDir := filepath.Join(blobsMemberDir(t, dir, testMemberA), "tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "blob-leftover"), []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}

	b, err := NewBlobs(dir)
	if err != nil {
		t.Fatalf("NewBlobs: %v", err)
	}
	if _, err := os.Stat(tmpDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("tmp/ should be gone after NewBlobs, Stat err = %v", err)
	}

	if err := b.Put(context.Background(), testMemberA, blobsHashTest, strings.NewReader("test")); err != nil {
		t.Fatalf("Put after NewBlobs: %v", err)
	}
	if info, err := os.Stat(tmpDir); err != nil || !info.IsDir() {
		t.Errorf("tmp/ should have been recreated, Stat err = %v", err)
	}
	got, _ := blobsRead(t, b, testMemberA, blobsHashTest)
	if string(got) != "test" {
		t.Errorf("content = %q, want %q", got, "test")
	}
}
