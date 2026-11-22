package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"backup-server/model"
)

const (
	backupTestHash         = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	backupTestHashHello    = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	backupTestHashEmpty    = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	backupLeakedErrorText  = "disk exploded at /srv/data/secret"
	backupTestBlobMaxHead  = 64
	backupTestLargeBodyLen = 20 << 20
)

// fakeBlobWriter is an in-memory BlobWriter that records its calls and
// returns the results and errors a test configures.
type fakeBlobWriter struct {
	missingResult []string
	missingErr    error
	putErr        error

	missingCalls    int
	missingMemberID string
	missingHashes   []string

	putCalls    int
	putMemberID string
	putHash     string
	putBody     io.Reader
	putHead     []byte // first bytes read from the body
	putBytes    int64  // total bytes read from the body
}

func (f *fakeBlobWriter) Missing(_ context.Context, memberID string, hashes []string) ([]string, error) {
	f.missingCalls++
	f.missingMemberID = memberID
	f.missingHashes = hashes
	return f.missingResult, f.missingErr
}

func (f *fakeBlobWriter) Put(_ context.Context, memberID, hash string, data io.Reader) error {
	f.putCalls++
	f.putMemberID = memberID
	f.putHash = hash
	f.putBody = data
	if f.putErr != nil {
		return f.putErr
	}
	buf := make([]byte, 32*1024)
	for {
		n, err := data.Read(buf)
		if room := backupTestBlobMaxHead - len(f.putHead); room > 0 {
			f.putHead = append(f.putHead, buf[:min(n, room)]...)
		}
		f.putBytes += int64(n)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// fakeSnapshotCreator is an in-memory SnapshotCreator that records its calls
// and returns the summary or error a test configures.
type fakeSnapshotCreator struct {
	summary model.SnapshotSummary
	err     error

	calls    int
	memberID string
	folder   string
	label    string
	files    []model.FileEntry
}

func (f *fakeSnapshotCreator) Create(_ context.Context, memberID, folderName, label string, files []model.FileEntry) (model.SnapshotSummary, error) {
	f.calls++
	f.memberID = memberID
	f.folder = folderName
	f.label = label
	f.files = files
	return f.summary, f.err
}

// backupPatternReader produces n bytes without keeping them in memory.
type backupPatternReader struct{ remaining int64 }

func (r *backupPatternReader) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > r.remaining {
		n = r.remaining
	}
	for i := int64(0); i < n; i++ {
		p[i] = 'x'
	}
	r.remaining -= n
	return int(n), nil
}

func backupTestMember() model.Member {
	return model.Member{ID: "m_3f9a1c7e5b2d4a60", Name: "Ana"}
}

func serveBackup(handler func(http.ResponseWriter, *http.Request, model.Member), req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler(rec, req, backupTestMember())
	return rec
}

// backupAssertJSONError checks the status, the JSON content type, the protocol
// error code and that the original error text did not reach the client.
func backupAssertJSONError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Errorf("status = %d, want %d (body %q)", rec.Code, wantStatus, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body is not JSON: %v (%q)", err, rec.Body.String())
	}
	if body.Error != wantCode {
		t.Errorf("error code = %q, want %q", body.Error, wantCode)
	}
	if strings.Contains(rec.Body.String(), backupLeakedErrorText) {
		t.Errorf("body leaks the original error text: %q", rec.Body.String())
	}
}

func TestProposeAnswersWithTheMissingHashes(t *testing.T) {
	threeHashes := `{"hashes":["` + backupTestHash + `","` + backupTestHashHello + `","` + backupTestHashEmpty + `"]}`

	tests := []struct {
		name       string
		body       string
		missing    []string
		err        error
		wantStatus int
		wantCode   string // protocol error code; empty for success
		wantBody   string // exact body on success
		wantCalls  int
		wantHashes []string
	}{
		{
			name:       "three hashes and one missing",
			body:       threeHashes,
			missing:    []string{backupTestHashHello},
			wantStatus: http.StatusOK,
			wantBody:   `{"missing":["` + backupTestHashHello + `"]}`,
			wantCalls:  1,
			wantHashes: []string{backupTestHash, backupTestHashHello, backupTestHashEmpty},
		},
		{
			name:       "empty list is valid",
			body:       `{"hashes":[]}`,
			wantStatus: http.StatusOK,
			wantBody:   `{"missing":[]}`,
			wantCalls:  1,
			wantHashes: []string{},
		},
		{
			name:       "nil from the storage becomes an empty list",
			body:       threeHashes,
			missing:    nil,
			wantStatus: http.StatusOK,
			wantBody:   `{"missing":[]}`,
			wantCalls:  1,
			wantHashes: []string{backupTestHash, backupTestHashHello, backupTestHashEmpty},
		},
		{name: "hashes absent", body: `{}`, wantStatus: http.StatusBadRequest, wantCode: "INVALID_REQUEST"},
		{name: "hashes null", body: `{"hashes":null}`, wantStatus: http.StatusBadRequest, wantCode: "INVALID_REQUEST"},
		{name: "broken JSON", body: `{"hashes":`, wantStatus: http.StatusBadRequest, wantCode: "INVALID_REQUEST"},
		{name: "empty body", body: ``, wantStatus: http.StatusBadRequest, wantCode: "INVALID_REQUEST"},
		{
			name:       "malformed hash is forwarded and the storage error becomes 400",
			body:       `{"hashes":["abc"]}`,
			err:        model.ErrInvalidInput,
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_REQUEST",
			wantCalls:  1,
			wantHashes: []string{"abc"},
		},
		{
			name:       "unexpected error is hidden",
			body:       threeHashes,
			err:        errors.New(backupLeakedErrorText),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
			wantCalls:  1,
			wantHashes: []string{backupTestHash, backupTestHashHello, backupTestHashEmpty},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blobs := &fakeBlobWriter{missingResult: tt.missing, missingErr: tt.err}
			h := &backupHandlers{blobs: blobs}
			req := httptest.NewRequest(http.MethodPost, "/v1/backup/propose", strings.NewReader(tt.body))

			rec := serveBackup(h.propose, req)

			if tt.wantCode != "" {
				backupAssertJSONError(t, rec, tt.wantStatus, tt.wantCode)
			} else {
				if rec.Code != tt.wantStatus {
					t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
				}
				if got := rec.Body.String(); got != tt.wantBody {
					t.Errorf("body = %q, want %q", got, tt.wantBody)
				}
			}
			if blobs.missingCalls != tt.wantCalls {
				t.Fatalf("Missing calls = %d, want %d", blobs.missingCalls, tt.wantCalls)
			}
			if tt.wantCalls > 0 {
				if blobs.missingMemberID != backupTestMember().ID {
					t.Errorf("member ID = %q, want %q", blobs.missingMemberID, backupTestMember().ID)
				}
				if !reflect.DeepEqual(blobs.missingHashes, tt.wantHashes) {
					t.Errorf("hashes = %v, want %v", blobs.missingHashes, tt.wantHashes)
				}
			}
		})
	}
}

func TestPutBlobPassesTheBodyStraightToTheStorage(t *testing.T) {
	tests := []struct {
		name       string
		hash       string
		body       func() io.Reader
		putErr     error
		wantStatus int
		wantCode   string // protocol error code; empty for success
		wantCalls  int
		wantHead   string
		wantBytes  int64
	}{
		{
			name:       "small body",
			hash:       backupTestHash,
			body:       func() io.Reader { return strings.NewReader("test") },
			wantStatus: http.StatusCreated,
			wantCalls:  1,
			wantHead:   "test",
			wantBytes:  4,
		},
		{
			name:       "empty body",
			hash:       backupTestHashEmpty,
			body:       func() io.Reader { return strings.NewReader("") },
			wantStatus: http.StatusCreated,
			wantCalls:  1,
			wantBytes:  0,
		},
		{
			name:       "20 MiB body",
			hash:       backupTestHash,
			body:       func() io.Reader { return &backupPatternReader{remaining: backupTestLargeBodyLen} },
			wantStatus: http.StatusCreated,
			wantCalls:  1,
			wantHead:   strings.Repeat("x", backupTestBlobMaxHead),
			wantBytes:  backupTestLargeBodyLen,
		},
		{
			name:       "malformed hash is forwarded and the body is not read",
			hash:       "abc",
			body:       func() io.Reader { return strings.NewReader("test") },
			putErr:     model.ErrInvalidInput,
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_REQUEST",
			wantCalls:  1,
			wantBytes:  0,
		},
		{
			name:       "content that does not match the hash",
			hash:       backupTestHash,
			body:       func() io.Reader { return strings.NewReader("other") },
			putErr:     fmt.Errorf("x: %w", model.ErrInvalidHash),
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_HASH",
			wantCalls:  1,
		},
		{
			name:       "unexpected error is hidden",
			hash:       backupTestHash,
			body:       func() io.Reader { return strings.NewReader("test") },
			putErr:     errors.New(backupLeakedErrorText),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
			wantCalls:  1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blobs := &fakeBlobWriter{putErr: tt.putErr}
			h := &backupHandlers{blobs: blobs}
			req := httptest.NewRequest(http.MethodPut, "/v1/blobs/"+tt.hash, tt.body())
			req.SetPathValue("hash", tt.hash)

			rec := serveBackup(h.putBlob, req)

			if tt.wantCode != "" {
				backupAssertJSONError(t, rec, tt.wantStatus, tt.wantCode)
			} else {
				if rec.Code != tt.wantStatus {
					t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
				}
				if rec.Body.Len() != 0 {
					t.Errorf("body = %q, want empty", rec.Body.String())
				}
			}
			if blobs.putCalls != tt.wantCalls {
				t.Fatalf("Put calls = %d, want %d", blobs.putCalls, tt.wantCalls)
			}
			if blobs.putMemberID != backupTestMember().ID {
				t.Errorf("member ID = %q, want %q", blobs.putMemberID, backupTestMember().ID)
			}
			if blobs.putHash != tt.hash {
				t.Errorf("hash = %q, want %q", blobs.putHash, tt.hash)
			}
			if blobs.putBody != req.Body {
				t.Error("Put did not receive r.Body itself")
			}
			if string(blobs.putHead) != tt.wantHead {
				t.Errorf("first bytes = %q, want %q", blobs.putHead, tt.wantHead)
			}
			if blobs.putBytes != tt.wantBytes {
				t.Errorf("bytes read = %d, want %d", blobs.putBytes, tt.wantBytes)
			}
		})
	}
}

func TestCreateSnapshotAnswersWithIDAndCreationTime(t *testing.T) {
	protocolBody := `{
  "folder_name": "Projetos_Faculdade",
  "label": "Entrega parcial",
  "files": [
    {"path": "docs/trabalho.txt", "size": 4, "mod_time": "2026-10-15T10:30:00Z", "hash": "` + backupTestHash + `"},
    {"path": "notas.txt", "size": 5, "mod_time": "2026-10-14T09:00:00Z", "hash": "` + backupTestHashHello + `"},
    {"path": "vazio.txt", "size": 0, "mod_time": "2026-10-13T08:00:00Z", "hash": "` + backupTestHashEmpty + `"}
  ]
}`
	protocolFiles := []model.FileEntry{
		{Path: "docs/trabalho.txt", Size: 4, ModTime: time.Date(2026, 10, 15, 10, 30, 0, 0, time.UTC), Hash: backupTestHash},
		{Path: "notas.txt", Size: 5, ModTime: time.Date(2026, 10, 14, 9, 0, 0, 0, time.UTC), Hash: backupTestHashHello},
		{Path: "vazio.txt", Size: 0, ModTime: time.Date(2026, 10, 13, 8, 0, 0, 0, time.UTC), Hash: backupTestHashEmpty},
	}
	summary := model.SnapshotSummary{
		ID:         "snap_3",
		FolderName: "Projetos_Faculdade",
		Label:      "Entrega parcial",
		CreatedAt:  time.Date(2026, 10, 15, 11, 35, 0, 0, time.UTC),
		FileCount:  3,
		TotalSize:  9,
	}
	created := `{"snapshot_id":"snap_3","created_at":"2026-10-15T11:35:00Z"}`

	tests := []struct {
		name       string
		body       string
		err        error
		wantStatus int
		wantCode   string // protocol error code; empty for success
		wantBody   string // exact body on success
		wantCalls  int
		wantFolder string
		wantLabel  string
		wantFiles  []model.FileEntry
	}{
		{
			name:       "request from the protocol",
			body:       protocolBody,
			wantStatus: http.StatusCreated,
			wantBody:   created,
			wantCalls:  1,
			wantFolder: "Projetos_Faculdade",
			wantLabel:  "Entrega parcial",
			wantFiles:  protocolFiles,
		},
		{
			name:       "without label",
			body:       `{"folder_name":"Fotos","files":[]}`,
			wantStatus: http.StatusCreated,
			wantBody:   created,
			wantCalls:  1,
			wantFolder: "Fotos",
			wantFiles:  []model.FileEntry{},
		},
		{name: "files absent", body: `{"folder_name":"Fotos"}`, wantStatus: http.StatusBadRequest, wantCode: "INVALID_REQUEST"},
		{name: "files null", body: `{"folder_name":"Fotos","files":null}`, wantStatus: http.StatusBadRequest, wantCode: "INVALID_REQUEST"},
		{
			name:       "mod_time that is not a date",
			body:       `{"folder_name":"Fotos","files":[{"path":"a.txt","size":1,"mod_time":"ontem","hash":"` + backupTestHash + `"}]}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_REQUEST",
		},
		{name: "broken JSON", body: `{"folder_name":`, wantStatus: http.StatusBadRequest, wantCode: "INVALID_REQUEST"},
		{name: "empty body", body: ``, wantStatus: http.StatusBadRequest, wantCode: "INVALID_REQUEST"},
		{
			name:       "invalid values are forwarded as they came and the storage error becomes 400",
			body:       `{"files":[{"path":"../x","size":1,"hash":"abc"}]}`,
			err:        model.ErrInvalidInput,
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_REQUEST",
			wantCalls:  1,
			wantFiles:  []model.FileEntry{{Path: "../x", Size: 1, Hash: "abc"}},
		},
		{
			name:       "missing blobs",
			body:       protocolBody,
			err:        fmt.Errorf("creating snapshot: %w", model.ErrMissingBlobs),
			wantStatus: http.StatusConflict,
			wantCode:   "MISSING_BLOBS",
			wantCalls:  1,
			wantFolder: "Projetos_Faculdade",
			wantLabel:  "Entrega parcial",
			wantFiles:  protocolFiles,
		},
		{
			name:       "unexpected error is hidden",
			body:       protocolBody,
			err:        errors.New(backupLeakedErrorText),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
			wantCalls:  1,
			wantFolder: "Projetos_Faculdade",
			wantLabel:  "Entrega parcial",
			wantFiles:  protocolFiles,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			creator := &fakeSnapshotCreator{summary: summary, err: tt.err}
			h := &backupHandlers{snapshots: creator}
			req := httptest.NewRequest(http.MethodPost, "/v1/snapshots", strings.NewReader(tt.body))

			rec := serveBackup(h.createSnapshot, req)

			if tt.wantCode != "" {
				backupAssertJSONError(t, rec, tt.wantStatus, tt.wantCode)
			} else {
				if rec.Code != tt.wantStatus {
					t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
				}
				if got := rec.Body.String(); got != tt.wantBody {
					t.Errorf("body = %q, want %q", got, tt.wantBody)
				}
			}
			if creator.calls != tt.wantCalls {
				t.Fatalf("Create calls = %d, want %d", creator.calls, tt.wantCalls)
			}
			if tt.wantCalls == 0 {
				return
			}
			if creator.memberID != backupTestMember().ID {
				t.Errorf("member ID = %q, want %q", creator.memberID, backupTestMember().ID)
			}
			if creator.folder != tt.wantFolder {
				t.Errorf("folder = %q, want %q", creator.folder, tt.wantFolder)
			}
			if creator.label != tt.wantLabel {
				t.Errorf("label = %q, want %q", creator.label, tt.wantLabel)
			}
			if !backupSameFiles(creator.files, tt.wantFiles) {
				t.Errorf("files = %+v, want %+v", creator.files, tt.wantFiles)
			}
		})
	}
}

// backupSameFiles compares two file lists, treating nil and empty as different
// and comparing dates with Equal.
func backupSameFiles(got, want []model.FileEntry) bool {
	if (got == nil) != (want == nil) || len(got) != len(want) {
		return false
	}
	for i := range got {
		g, w := got[i], want[i]
		if g.Path != w.Path || g.Size != w.Size || g.Hash != w.Hash || !g.ModTime.Equal(w.ModTime) {
			return false
		}
	}
	return true
}
