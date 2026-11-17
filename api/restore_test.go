package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"backup-server/model"
)

const restoreLeakedErrorText = "disk exploded at /srv/data/secret"

const restoreTwoSummariesJSON = `[
	{"snapshot_id":"snap_2","folder_name":"Projetos_Faculdade","label":"antes da prova","created_at":"2026-11-14T10:00:00Z","file_count":3,"total_size":1500},
	{"snapshot_id":"snap_1","folder_name":"Fotos","label":"","created_at":"2026-11-13T09:30:00Z","file_count":1,"total_size":42}
]`

const restoreTwoFilesSnapshotJSON = `{
	"snapshot_id":"snap_7","folder_name":"Projetos_Faculdade","label":"final","created_at":"2026-11-14T10:00:00Z",
	"files":[
		{"path":"main.go","size":120,"mod_time":"2026-11-14T09:00:00Z","hash":"` + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" + `"},
		{"path":"docs/readme.md","size":80,"mod_time":"2026-11-13T08:00:00Z","hash":"` + "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" + `"}
	]
}`

type fakeSnapshotStore struct {
	summaries []model.SnapshotSummary
	snapshot  model.Snapshot
	err       error

	gotMemberID   string
	gotFolder     string
	gotSnapshotID string
}

func (f *fakeSnapshotStore) List(_ context.Context, memberID, folder string) ([]model.SnapshotSummary, error) {
	f.gotMemberID = memberID
	f.gotFolder = folder
	return f.summaries, f.err
}

func (f *fakeSnapshotStore) Get(_ context.Context, memberID, snapshotID string) (model.Snapshot, error) {
	f.gotMemberID = memberID
	f.gotSnapshotID = snapshotID
	return f.snapshot, f.err
}

func (f *fakeSnapshotStore) Delete(_ context.Context, memberID, snapshotID string) error {
	f.gotMemberID = memberID
	f.gotSnapshotID = snapshotID
	return f.err
}

type fakeBlobReader struct {
	content io.Reader
	size    int64
	err     error

	gotMemberID string
	gotHash     string
	closed      bool
}

func (f *fakeBlobReader) Open(_ context.Context, memberID, hash string) (io.ReadCloser, int64, error) {
	f.gotMemberID = memberID
	f.gotHash = hash
	if f.err != nil {
		return nil, 0, f.err
	}
	return &restoreCloseRecorder{Reader: f.content, onClose: func() { f.closed = true }}, f.size, nil
}

type restoreCloseRecorder struct {
	io.Reader
	onClose func()
}

func (c *restoreCloseRecorder) Close() error {
	c.onClose()
	return nil
}

type restoreFailingReader struct {
	prefix     []byte
	err        error
	prefixSent bool
}

func (r *restoreFailingReader) Read(p []byte) (int, error) {
	if !r.prefixSent {
		r.prefixSent = true
		return copy(p, r.prefix), nil
	}
	return 0, r.err
}

type restoreProbeWriter struct {
	*httptest.ResponseRecorder
	bytesWritten int
}

func (w *restoreProbeWriter) Write(data []byte) (int, error) {
	w.bytesWritten += len(data)
	return w.ResponseRecorder.Write(data)
}

type restoreProbeReader struct {
	remaining         int
	writer            *restoreProbeWriter
	writtenAtLastRead int
}

func (r *restoreProbeReader) Read(p []byte) (int, error) {
	r.writtenAtLastRead = r.writer.bytesWritten
	if r.remaining == 0 {
		return 0, io.EOF
	}
	count := len(p)
	if count > r.remaining {
		count = r.remaining
	}
	for i := 0; i < count; i++ {
		p[i] = 'x'
	}
	r.remaining -= count
	return count, nil
}

func restoreTestMember() model.Member {
	return model.Member{ID: "member-ana"}
}

func newRestoreRequest(method, target, pathKey, pathValue string) *http.Request {
	req := httptest.NewRequest(method, target, nil)
	if pathKey != "" {
		req.SetPathValue(pathKey, pathValue)
	}
	return req
}

func restoreDecodeJSON[T any](t *testing.T, raw string) T {
	t.Helper()
	var value T
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		t.Fatalf("decoding JSON %q: %v", raw, err)
	}
	return value
}

func restoreAssertJSONError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Errorf("status = %d, want %d", rec.Code, wantStatus)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", contentType)
	}
	body := rec.Body.String()
	fields := restoreDecodeJSON[map[string]json.RawMessage](t, body)
	if _, ok := fields["error"]; !ok {
		t.Errorf("body %q has no \"error\" field", body)
	}
	if wantCode != "" && !strings.Contains(body, wantCode) {
		t.Errorf("body %q does not contain code %q", body, wantCode)
	}
	if strings.Contains(body, restoreLeakedErrorText) {
		t.Errorf("body %q leaks the original error text", body)
	}
}

func TestListSnapshotsReturnsProtocolFields(t *testing.T) {
	store := &fakeSnapshotStore{summaries: restoreDecodeJSON[[]model.SnapshotSummary](t, restoreTwoSummariesJSON)}
	handlers := &restoreHandlers{snapshots: store}
	rec := httptest.NewRecorder()

	handlers.listSnapshots(rec, httptest.NewRequest(http.MethodGet, "/v1/snapshots", nil), restoreTestMember())

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := restoreDecodeJSON[struct {
		Snapshots []map[string]any `json:"snapshots"`
	}](t, rec.Body.String())
	if len(body.Snapshots) != 2 {
		t.Fatalf("got %d snapshots, want 2", len(body.Snapshots))
	}
	wantFields := []string{"snapshot_id", "folder_name", "label", "created_at", "file_count", "total_size"}
	for index, item := range body.Snapshots {
		if len(item) != len(wantFields) {
			t.Errorf("item %d has %d fields, want %d: %v", index, len(item), len(wantFields), item)
		}
		for _, field := range wantFields {
			if _, ok := item[field]; !ok {
				t.Errorf("item %d is missing field %q", index, field)
			}
		}
	}
	if store.gotMemberID != restoreTestMember().ID {
		t.Errorf("store received member %q, want %q", store.gotMemberID, restoreTestMember().ID)
	}
	if store.gotFolder != "" {
		t.Errorf("store received folder %q, want empty", store.gotFolder)
	}
}

func TestListSnapshotsForwardsFolderFilter(t *testing.T) {
	store := &fakeSnapshotStore{}
	handlers := &restoreHandlers{snapshots: store}
	rec := httptest.NewRecorder()

	handlers.listSnapshots(rec, httptest.NewRequest(http.MethodGet, "/v1/snapshots?folder=Projetos_Faculdade", nil), restoreTestMember())

	if store.gotFolder != "Projetos_Faculdade" {
		t.Errorf("store received folder %q, want %q", store.gotFolder, "Projetos_Faculdade")
	}
}

func TestListSnapshotsNeverReturnsNullList(t *testing.T) {
	handlers := &restoreHandlers{snapshots: &fakeSnapshotStore{summaries: nil}}
	rec := httptest.NewRecorder()

	handlers.listSnapshots(rec, httptest.NewRequest(http.MethodGet, "/v1/snapshots", nil), restoreTestMember())

	fields := restoreDecodeJSON[map[string]json.RawMessage](t, rec.Body.String())
	if got := string(fields["snapshots"]); got != "[]" {
		t.Errorf("snapshots = %s, want []", got)
	}
}

func TestListSnapshotsHidesUnexpectedError(t *testing.T) {
	handlers := &restoreHandlers{snapshots: &fakeSnapshotStore{err: errors.New(restoreLeakedErrorText)}}
	rec := httptest.NewRecorder()

	handlers.listSnapshots(rec, httptest.NewRequest(http.MethodGet, "/v1/snapshots", nil), restoreTestMember())

	restoreAssertJSONError(t, rec, http.StatusInternalServerError, "")
}

func TestGetSnapshotReturnsFullSnapshot(t *testing.T) {
	store := &fakeSnapshotStore{snapshot: restoreDecodeJSON[model.Snapshot](t, restoreTwoFilesSnapshotJSON)}
	handlers := &restoreHandlers{snapshots: store}
	rec := httptest.NewRecorder()

	handlers.getSnapshot(rec, newRestoreRequest(http.MethodGet, "/v1/snapshots/snap_7", "snapshot_id", "snap_7"), restoreTestMember())

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := restoreDecodeJSON[map[string]any](t, rec.Body.String())
	for _, field := range []string{"snapshot_id", "folder_name", "label", "created_at", "files"} {
		if _, ok := body[field]; !ok {
			t.Errorf("body is missing field %q", field)
		}
	}
	files, ok := body["files"].([]any)
	if !ok || len(files) != 2 {
		t.Fatalf("files = %v, want a list with 2 entries", body["files"])
	}
	for index, file := range files {
		entry := file.(map[string]any)
		for _, field := range []string{"path", "size", "mod_time", "hash"} {
			if _, ok := entry[field]; !ok {
				t.Errorf("file %d is missing field %q", index, field)
			}
		}
	}
	if store.gotMemberID != restoreTestMember().ID || store.gotSnapshotID != "snap_7" {
		t.Errorf("store received (%q, %q), want (%q, %q)", store.gotMemberID, store.gotSnapshotID, restoreTestMember().ID, "snap_7")
	}
}

func TestGetSnapshotNeverReturnsNullFiles(t *testing.T) {
	handlers := &restoreHandlers{snapshots: &fakeSnapshotStore{snapshot: model.Snapshot{}}}
	rec := httptest.NewRecorder()

	handlers.getSnapshot(rec, newRestoreRequest(http.MethodGet, "/v1/snapshots/snap_1", "snapshot_id", "snap_1"), restoreTestMember())

	fields := restoreDecodeJSON[map[string]json.RawMessage](t, rec.Body.String())
	if got := string(fields["files"]); got != "[]" {
		t.Errorf("files = %s, want []", got)
	}
}

func TestGetSnapshotForwardsMalformedIDAndMapsError(t *testing.T) {
	store := &fakeSnapshotStore{err: fmt.Errorf("%w: %s", model.ErrInvalidInput, restoreLeakedErrorText)}
	handlers := &restoreHandlers{snapshots: store}
	rec := httptest.NewRecorder()

	handlers.getSnapshot(rec, newRestoreRequest(http.MethodGet, "/v1/snapshots/snap_01", "snapshot_id", "snap_01"), restoreTestMember())

	restoreAssertJSONError(t, rec, http.StatusBadRequest, "INVALID_REQUEST")
	if store.gotSnapshotID != "snap_01" {
		t.Errorf("store received id %q, want %q", store.gotSnapshotID, "snap_01")
	}
}

func TestGetBlobStreamsContentWithHeaders(t *testing.T) {
	hash := strings.Repeat("a", 64)
	blobs := &fakeBlobReader{content: strings.NewReader("test"), size: 4}
	handlers := &restoreHandlers{blobs: blobs}
	rec := httptest.NewRecorder()

	handlers.getBlob(rec, newRestoreRequest(http.MethodGet, "/v1/blobs/"+hash, "hash", hash), restoreTestMember())

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("Content-Type = %q, want application/octet-stream", got)
	}
	if got := rec.Header().Get("Content-Length"); got != "4" {
		t.Errorf("Content-Length = %q, want 4", got)
	}
	if got := rec.Body.String(); got != "test" {
		t.Errorf("body = %q, want %q", got, "test")
	}
	if blobs.gotMemberID != restoreTestMember().ID || blobs.gotHash != hash {
		t.Errorf("reader received (%q, %q), want (%q, %q)", blobs.gotMemberID, blobs.gotHash, restoreTestMember().ID, hash)
	}
	if !blobs.closed {
		t.Error("content was not closed")
	}
}

func TestGetBlobCopiesInStreamInsteadOfReadingEverythingFirst(t *testing.T) {
	const size = 1 << 20
	writer := &restoreProbeWriter{ResponseRecorder: httptest.NewRecorder()}
	reader := &restoreProbeReader{remaining: size, writer: writer}
	handlers := &restoreHandlers{blobs: &fakeBlobReader{content: reader, size: size}}

	handlers.getBlob(writer, newRestoreRequest(http.MethodGet, "/v1/blobs/x", "hash", "x"), restoreTestMember())

	if writer.bytesWritten != size {
		t.Fatalf("response received %d bytes, want %d", writer.bytesWritten, size)
	}
	if reader.writtenAtLastRead == 0 {
		t.Error("nothing was written to the response before the content was fully read: the copy is not streaming")
	}
}

func TestGetBlobOpenErrorSendsJSONWithoutBlobHeaders(t *testing.T) {
	blobs := &fakeBlobReader{err: fmt.Errorf("%w: %s", model.ErrInvalidInput, restoreLeakedErrorText)}
	handlers := &restoreHandlers{blobs: blobs}
	rec := httptest.NewRecorder()

	handlers.getBlob(rec, newRestoreRequest(http.MethodGet, "/v1/blobs/abc", "hash", "abc"), restoreTestMember())

	restoreAssertJSONError(t, rec, http.StatusBadRequest, "INVALID_REQUEST")
	if got := rec.Header().Get("Content-Length"); got != "" && got != strconv.Itoa(rec.Body.Len()) {
		t.Errorf("Content-Length = %q, want empty or the size of the JSON body", got)
	}
	if blobs.gotHash != "abc" {
		t.Errorf("reader received hash %q, want %q", blobs.gotHash, "abc")
	}
}

func TestGetBlobInterruptedCopyClosesContent(t *testing.T) {
	blobs := &fakeBlobReader{
		content: &restoreFailingReader{prefix: []byte("partial"), err: errors.New("connection reset")},
		size:    100,
	}
	handlers := &restoreHandlers{blobs: blobs}
	rec := httptest.NewRecorder()

	handlers.getBlob(rec, newRestoreRequest(http.MethodGet, "/v1/blobs/x", "hash", "x"), restoreTestMember())

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d (already sent before the failure)", rec.Code, http.StatusOK)
	}
	if got := rec.Body.String(); got != "partial" {
		t.Errorf("body = %q, want %q", got, "partial")
	}
	if !blobs.closed {
		t.Error("content was not closed after the interrupted copy")
	}
}

func TestDeleteSnapshotRespondsNoContent(t *testing.T) {
	store := &fakeSnapshotStore{}
	handlers := &restoreHandlers{snapshots: store}
	rec := httptest.NewRecorder()

	handlers.deleteSnapshot(rec, newRestoreRequest(http.MethodDelete, "/v1/snapshots/snap_3", "snapshot_id", "snap_3"), restoreTestMember())

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rec.Body.String())
	}
	if store.gotMemberID != restoreTestMember().ID || store.gotSnapshotID != "snap_3" {
		t.Errorf("store received (%q, %q), want (%q, %q)", store.gotMemberID, store.gotSnapshotID, restoreTestMember().ID, "snap_3")
	}
}

func TestDeleteSnapshotForwardsMalformedIDAndMapsError(t *testing.T) {
	store := &fakeSnapshotStore{err: fmt.Errorf("%w: %s", model.ErrInvalidInput, restoreLeakedErrorText)}
	handlers := &restoreHandlers{snapshots: store}
	rec := httptest.NewRecorder()

	handlers.deleteSnapshot(rec, newRestoreRequest(http.MethodDelete, "/v1/snapshots/snap_0", "snapshot_id", "snap_0"), restoreTestMember())

	restoreAssertJSONError(t, rec, http.StatusBadRequest, "INVALID_REQUEST")
	if store.gotSnapshotID != "snap_0" {
		t.Errorf("store received id %q, want %q", store.gotSnapshotID, "snap_0")
	}
}
