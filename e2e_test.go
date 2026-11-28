package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"backup-server/api"
	"backup-server/console"
	"backup-server/storage"
)

// ---------------------------------------------------------------------------
// Helpers (all prefixed with e2e to avoid name clashes inside package main)
// ---------------------------------------------------------------------------

// e2eServer is a full server: real storage, real HTTP and real host console.
type e2eServer struct {
	app *app
	srv *httptest.Server
	con *console.Console
	out *bytes.Buffer
	dir string
}

// e2eResp is a fully read HTTP response.
type e2eResp struct {
	status int
	header http.Header
	body   []byte
}

// e2eFile is a file entry of a snapshot, as sent in the protocol.
type e2eFile struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time"`
	Hash    string `json:"hash"`
}

// e2eContents maps each known hash to its content.
var e2eContents = map[string]string{hashTest: "test", hashHello: "hello", hashEmpty: ""}

// e2eFiles returns the three files of the protocol example.
func e2eFiles() []e2eFile {
	return []e2eFile{
		{"docs/trabalho.txt", 4, "2026-10-15T10:30:00Z", hashTest},
		{"notas.txt", 5, "2026-10-14T09:00:00Z", hashHello},
		{"vazio.txt", 0, "2026-10-13T08:00:00Z", hashEmpty},
	}
}

func startE2E(t *testing.T, dir string) *e2eServer {
	t.Helper()
	a, err := newApp(dir)
	if err != nil {
		t.Fatalf("newApp: %v", err)
	}
	srv := httptest.NewServer(api.NewHandler(a.apiDeps()))
	t.Cleanup(srv.Close)
	out := &bytes.Buffer{}
	con := console.New(a.consoleDeps(), strings.NewReader(""), out)
	return &e2eServer{app: a, srv: srv, con: con, out: out, dir: dir}
}

// e2eConsole runs a host command and returns what it printed.
func e2eConsole(t *testing.T, s *e2eServer, line string) string {
	t.Helper()
	s.out.Reset()
	if err := s.con.Execute(context.Background(), line); err != nil {
		t.Fatalf("console %q: %v", line, err)
	}
	return s.out.String()
}

func e2eAddMember(t *testing.T, s *e2eServer, name string) string {
	t.Helper()
	const prefix = "Credential (shown only once): "
	for _, line := range strings.Split(e2eConsole(t, s, "add-member "+name), "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	t.Fatalf("credential not found in console output")
	return ""
}

// e2eID returns the member ID part of a credential.
func e2eID(cred string) string { return strings.SplitN(cred, ":", 2)[0] }

// e2eRequest sends a request and returns the response with the body unread.
func e2eRequest(s *e2eServer, method, path, cred string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequest(method, s.srv.URL+path, body)
	if err != nil {
		return nil, err
	}
	if cred != "" {
		req.Header.Set("Authorization", "Member "+cred)
	}
	return http.DefaultClient.Do(req)
}

// e2eRaw is like e2eRequest but reads the body. It never calls t.Fatal, so
// it is safe to use from other goroutines.
func e2eRaw(s *e2eServer, method, path, cred string, body io.Reader) (e2eResp, error) {
	resp, err := e2eRequest(s, method, path, cred, body)
	if err != nil {
		return e2eResp{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return e2eResp{}, err
	}
	return e2eResp{status: resp.StatusCode, header: resp.Header, body: data}, nil
}

// e2eBodyOf turns nil, string, []byte, io.Reader or any JSON value into a body.
func e2eBodyOf(t *testing.T, body any) io.Reader {
	t.Helper()
	switch b := body.(type) {
	case nil:
		return nil
	case string:
		return strings.NewReader(b)
	case []byte:
		return bytes.NewReader(b)
	case io.Reader:
		return b
	}
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	return bytes.NewReader(data)
}

func e2eDo(t *testing.T, s *e2eServer, method, path, cred string, body any) e2eResp {
	t.Helper()
	r, err := e2eRaw(s, method, path, cred, e2eBodyOf(t, body))
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return r
}

func e2eDecode(t *testing.T, data []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("decoding %q: %v", data, err)
	}
}

// e2eField returns the raw JSON of a top-level field of a JSON object.
func e2eField(t *testing.T, data []byte, field string) string {
	t.Helper()
	var m map[string]json.RawMessage
	e2eDecode(t, data, &m)
	return string(m[field])
}

// e2eExpect checks status, JSON content type, the error code and that the
// body does not leak the server's data folder.
func e2eExpect(t *testing.T, s *e2eServer, r e2eResp, status int, code string) {
	t.Helper()
	if r.status != status {
		t.Fatalf("status = %d, want %d (body %s)", r.status, status, r.body)
	}
	if ct := r.header.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want JSON", ct)
	}
	var e struct {
		Error string `json:"error"`
	}
	e2eDecode(t, r.body, &e)
	if e.Error != code {
		t.Errorf("error = %q, want %q", e.Error, code)
	}
	if strings.Contains(string(r.body), s.dir) {
		t.Errorf("error body leaks the data folder: %s", r.body)
	}
}

func e2ePutBlob(t *testing.T, s *e2eServer, cred, hash, content string) {
	t.Helper()
	if r := e2eDo(t, s, "PUT", "/v1/blobs/"+hash, cred, content); r.status != 201 {
		t.Fatalf("PUT blob %s: status %d, body %s", hash, r.status, r.body)
	}
}

func e2eCreateSnapshot(t *testing.T, s *e2eServer, cred, folder, label string, files []e2eFile) string {
	t.Helper()
	body := map[string]any{"folder_name": folder, "label": label, "files": files}
	r := e2eDo(t, s, "POST", "/v1/snapshots", cred, body)
	if r.status != 201 {
		t.Fatalf("POST snapshot: status %d, body %s", r.status, r.body)
	}
	var out struct {
		SnapshotID string `json:"snapshot_id"`
	}
	e2eDecode(t, r.body, &out)
	return out.SnapshotID
}

// e2eList lists snapshots and returns their IDs and the raw "snapshots" JSON.
func e2eList(t *testing.T, s *e2eServer, cred, query string) ([]string, string) {
	t.Helper()
	r := e2eDo(t, s, "GET", "/v1/snapshots"+query, cred, nil)
	if r.status != 200 {
		t.Fatalf("GET snapshots: status %d, body %s", r.status, r.body)
	}
	var out struct {
		Snapshots []struct {
			SnapshotID string `json:"snapshot_id"`
			FileCount  int    `json:"file_count"`
			TotalSize  int64  `json:"total_size"`
		} `json:"snapshots"`
	}
	e2eDecode(t, r.body, &out)
	ids := []string{}
	for _, sn := range out.Snapshots {
		ids = append(ids, sn.SnapshotID)
	}
	return ids, e2eField(t, r.body, "snapshots")
}

// e2eMissing runs propose and returns the "missing" list.
func e2eMissing(t *testing.T, s *e2eServer, cred string, hashes ...string) []string {
	t.Helper()
	r := e2eDo(t, s, "POST", "/v1/backup/propose", cred, map[string]any{"hashes": hashes})
	if r.status != 200 {
		t.Fatalf("propose: status %d, body %s", r.status, r.body)
	}
	if e2eField(t, r.body, "missing") == "null" {
		t.Errorf("missing is null, want a list")
	}
	var out struct {
		Missing []string `json:"missing"`
	}
	e2eDecode(t, r.body, &out)
	return out.Missing
}

func e2eEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// e2eGetBlob downloads a blob and checks that it equals want.
func e2eGetBlob(t *testing.T, s *e2eServer, cred, hash, want string) e2eResp {
	t.Helper()
	r := e2eDo(t, s, "GET", "/v1/blobs/"+hash, cred, nil)
	if r.status != 200 {
		t.Fatalf("GET blob %s: status %d, body %s", hash, r.status, r.body)
	}
	if string(r.body) != want {
		t.Errorf("blob %s = %q, want %q", hash, r.body, want)
	}
	return r
}

// e2ePattern is a reader that repeats a pattern without storing it in memory.
type e2ePattern struct {
	left int64
	pos  int
}

const e2ePatternText = "backup-server-e2e-pattern-0123456789\n"

func (p *e2ePattern) Read(b []byte) (int, error) {
	if p.left <= 0 {
		return 0, io.EOF
	}
	if int64(len(b)) > p.left {
		b = b[:p.left]
	}
	for i := range b {
		b[i] = e2ePatternText[p.pos%len(e2ePatternText)]
		p.pos++
	}
	p.left -= int64(len(b))
	return len(b), nil
}

// ---------------------------------------------------------------------------
// Scenario 1: full flow of one member
// ---------------------------------------------------------------------------

func TestE2EFullFlow(t *testing.T) {
	s := startE2E(t, t.TempDir())
	cred := e2eAddMember(t, s, "Ana")
	if !strings.Contains(e2eConsole(t, s, "list-members"), "Ana") {
		t.Fatalf("list-members does not show Ana")
	}

	all := []string{hashTest, hashHello, hashEmpty}
	if got := e2eMissing(t, s, cred, all...); !e2eEqual(got, all) {
		t.Fatalf("missing = %v, want %v", got, all)
	}
	for _, h := range all {
		e2ePutBlob(t, s, cred, h, e2eContents[h])
	}
	if got := e2eMissing(t, s, cred, all...); len(got) != 0 {
		t.Fatalf("missing after upload = %v, want empty", got)
	}

	files := e2eFiles()
	body := map[string]any{"folder_name": "Projetos_Faculdade", "label": "Entrega parcial", "files": files}
	r := e2eDo(t, s, "POST", "/v1/snapshots", cred, body)
	if r.status != 201 {
		t.Fatalf("create snapshot: status %d, body %s", r.status, r.body)
	}
	var created struct {
		SnapshotID string `json:"snapshot_id"`
		CreatedAt  string `json:"created_at"`
	}
	e2eDecode(t, r.body, &created)
	if created.SnapshotID != "snap_1" {
		t.Errorf("snapshot_id = %q, want snap_1", created.SnapshotID)
	}
	if _, err := time.Parse(time.RFC3339, created.CreatedAt); err != nil {
		t.Errorf("created_at %q is not RFC 3339: %v", created.CreatedAt, err)
	}

	r = e2eDo(t, s, "GET", "/v1/snapshots", cred, nil)
	var list struct {
		Snapshots []struct {
			FileCount int   `json:"file_count"`
			TotalSize int64 `json:"total_size"`
		} `json:"snapshots"`
	}
	e2eDecode(t, r.body, &list)
	if len(list.Snapshots) != 1 || list.Snapshots[0].FileCount != 3 || list.Snapshots[0].TotalSize != 9 {
		t.Fatalf("unexpected list: %s", r.body)
	}

	r = e2eDo(t, s, "GET", "/v1/snapshots/snap_1", cred, nil)
	var detail struct {
		Files []e2eFile `json:"files"`
	}
	e2eDecode(t, r.body, &detail)
	if len(detail.Files) != len(files) {
		t.Fatalf("snapshot has %d files, want %d", len(detail.Files), len(files))
	}
	for i, f := range detail.Files {
		if f != files[i] {
			t.Errorf("file %d = %+v, want %+v", i, f, files[i])
		}
	}

	for _, f := range files {
		r := e2eGetBlob(t, s, cred, f.Hash, e2eContents[f.Hash])
		if got := r.header.Get("Content-Length"); got != strconv.Itoa(len(e2eContents[f.Hash])) {
			t.Errorf("Content-Length = %q for %s", got, f.Hash)
		}
		if ct := r.header.Get("Content-Type"); ct != "application/octet-stream" {
			t.Errorf("Content-Type = %q", ct)
		}
	}

	photos := []e2eFile{{"a.txt", 4, "2026-10-15T10:30:00Z", hashTest}}
	if id := e2eCreateSnapshot(t, s, cred, "Fotos", "", photos); id != "snap_2" {
		t.Fatalf("second snapshot = %q, want snap_2", id)
	}
	if ids, _ := e2eList(t, s, cred, ""); !e2eEqual(ids, []string{"snap_2", "snap_1"}) {
		t.Errorf("order = %v, want [snap_2 snap_1]", ids)
	}
	if ids, _ := e2eList(t, s, cred, "?folder=Projetos_Faculdade"); !e2eEqual(ids, []string{"snap_1"}) {
		t.Errorf("folder filter = %v, want [snap_1]", ids)
	}
	if ids, raw := e2eList(t, s, cred, "?folder=projetos_faculdade"); len(ids) != 0 || raw != "[]" {
		t.Errorf("lowercase filter = %v (%s), want []", ids, raw)
	}

	if r := e2eDo(t, s, "DELETE", "/v1/snapshots/snap_1", cred, nil); r.status != 204 {
		t.Fatalf("DELETE: status %d", r.status)
	}
	e2eExpect(t, s, e2eDo(t, s, "GET", "/v1/snapshots/snap_1", cred, nil), 404, "NOT_FOUND")
	e2eGetBlob(t, s, cred, hashHello, "hello") // blobs survive snapshot deletion
	if ids, _ := e2eList(t, s, cred, ""); !e2eEqual(ids, []string{"snap_2"}) {
		t.Errorf("after delete = %v, want [snap_2]", ids)
	}
}

// ---------------------------------------------------------------------------
// Scenario 2: main errors
// ---------------------------------------------------------------------------

// e2eWrongCred returns a credential with the real member ID and a key of the
// same length as the real one, but with the wrong value.
func e2eWrongCred(cred string) string {
	id, key, _ := strings.Cut(cred, ":")
	return id + ":" + strings.Repeat("0", len(key))
}

func TestE2EErrors(t *testing.T) {
	s := startE2E(t, t.TempDir())
	cred := e2eAddMember(t, s, "Ana")

	// Missing header and wrong key must look exactly the same, on every route.
	wrong := e2eWrongCred(cred)
	routes := []struct{ method, path, body string }{
		{"GET", "/v1/snapshots", ""},
		{"POST", "/v1/snapshots", `{"folder_name":"F","files":[]}`},
		{"GET", "/v1/snapshots/snap_1", ""},
		{"DELETE", "/v1/snapshots/snap_1", ""},
		{"POST", "/v1/backup/propose", `{"hashes":[]}`},
		{"PUT", "/v1/blobs/" + hashTest, "test"},
		{"GET", "/v1/blobs/" + hashTest, ""},
	}
	for _, rt := range routes {
		noHeader := e2eDo(t, s, rt.method, rt.path, "", rt.body)
		badKey := e2eDo(t, s, rt.method, rt.path, wrong, rt.body)
		e2eExpect(t, s, noHeader, 401, "UNAUTHORIZED")
		e2eExpect(t, s, badKey, 401, "UNAUTHORIZED")
		if !bytes.Equal(noHeader.body, badKey.body) {
			t.Errorf("%s %s: 401 bodies differ: %s vs %s", rt.method, rt.path, noHeader.body, badKey.body)
		}
	}

	// Blob whose content does not match the hash in the URL.
	e2eExpect(t, s, e2eDo(t, s, "PUT", "/v1/blobs/"+hashTest, cred, "hello"), 400, "INVALID_HASH")
	if got := e2eMissing(t, s, cred, hashTest); !e2eEqual(got, []string{hashTest}) {
		t.Errorf("after bad PUT missing = %v, want [%s]", got, hashTest)
	}
	e2eExpect(t, s, e2eDo(t, s, "PUT", "/v1/blobs/abc", cred, "x"), 400, "INVALID_REQUEST")

	notCreated := func() {
		t.Helper()
		if ids, raw := e2eList(t, s, cred, ""); len(ids) != 0 || raw != "[]" {
			t.Errorf("snapshots = %v (%s), want none", ids, raw)
		}
	}

	// Snapshot citing a blob that was never uploaded.
	missing := map[string]any{"folder_name": "F", "files": []e2eFile{{"a.txt", 5, "2026-10-15T10:30:00Z", hashHello}}}
	e2eExpect(t, s, e2eDo(t, s, "POST", "/v1/snapshots", cred, missing), 409, "MISSING_BLOBS")
	notCreated()

	// With the blob present, the invalid snapshots must fail for their own reason.
	e2ePutBlob(t, s, cred, hashEmpty, "")
	badPath := map[string]any{"folder_name": "F", "files": []e2eFile{{"../x", 0, "2026-10-15T10:30:00Z", hashEmpty}}}
	e2eExpect(t, s, e2eDo(t, s, "POST", "/v1/snapshots", cred, badPath), 400, "INVALID_REQUEST")
	noModTime := map[string]any{"folder_name": "F", "files": []map[string]any{{"path": "a.txt", "size": 0, "hash": hashEmpty}}}
	e2eExpect(t, s, e2eDo(t, s, "POST", "/v1/snapshots", cred, noModTime), 400, "INVALID_REQUEST")
	e2eExpect(t, s, e2eDo(t, s, "POST", "/v1/snapshots", cred, "{"), 400, "INVALID_REQUEST")
	e2eExpect(t, s, e2eDo(t, s, "POST", "/v1/snapshots", cred, `{"folder_name":"F"}`), 400, "INVALID_REQUEST")
	notCreated()

	e2eExpect(t, s, e2eDo(t, s, "POST", "/v1/backup/propose", cred, `{}`), 400, "INVALID_REQUEST")

	e2eExpect(t, s, e2eDo(t, s, "GET", "/v1/snapshots/snap_99", cred, nil), 404, "NOT_FOUND")
	e2eExpect(t, s, e2eDo(t, s, "GET", "/v1/blobs/"+hashHello, cred, nil), 404, "NOT_FOUND")
	e2eExpect(t, s, e2eDo(t, s, "GET", "/v1/snapshots/snap_01", cred, nil), 400, "INVALID_REQUEST")
	e2eExpect(t, s, e2eDo(t, s, "GET", "/v1/nada", cred, nil), 404, "NOT_FOUND")
}

// ---------------------------------------------------------------------------
// Scenario 3: isolation between members
// ---------------------------------------------------------------------------

func TestE2EIsolation(t *testing.T) {
	s := startE2E(t, t.TempDir())
	ana := e2eAddMember(t, s, "Ana")
	bia := e2eAddMember(t, s, "Bia")

	e2ePutBlob(t, s, ana, hashTest, "test")
	files := []e2eFile{{"a.txt", 4, "2026-10-15T10:30:00Z", hashTest}}
	if id := e2eCreateSnapshot(t, s, ana, "Docs", "", files); id != "snap_1" {
		t.Fatalf("Ana snapshot = %q", id)
	}

	e2eExpect(t, s, e2eDo(t, s, "GET", "/v1/blobs/"+hashTest, bia, nil), 404, "NOT_FOUND")
	e2eExpect(t, s, e2eDo(t, s, "GET", "/v1/snapshots/snap_1", bia, nil), 404, "NOT_FOUND")
	e2eExpect(t, s, e2eDo(t, s, "DELETE", "/v1/snapshots/snap_1", bia, nil), 404, "NOT_FOUND")
	if ids, _ := e2eList(t, s, ana, ""); !e2eEqual(ids, []string{"snap_1"}) {
		t.Errorf("Ana's snapshots = %v, want [snap_1]", ids)
	}
	if ids, raw := e2eList(t, s, bia, ""); len(ids) != 0 || raw != "[]" {
		t.Errorf("Bia's snapshots = %v (%s), want []", ids, raw)
	}
	if got := e2eMissing(t, s, bia, hashTest); !e2eEqual(got, []string{hashTest}) {
		t.Errorf("Bia's missing = %v, want [%s]", got, hashTest)
	}
	body := map[string]any{"folder_name": "Docs", "files": files}
	e2eExpect(t, s, e2eDo(t, s, "POST", "/v1/snapshots", bia, body), 409, "MISSING_BLOBS")

	e2ePutBlob(t, s, bia, hashTest, "test")
	if id := e2eCreateSnapshot(t, s, bia, "Docs", "", files); id != "snap_1" {
		t.Errorf("Bia snapshot = %q, want snap_1 (numbering is per member)", id)
	}
}

// ---------------------------------------------------------------------------
// Scenario 4: removing a member
// ---------------------------------------------------------------------------

func TestE2ERemoveMember(t *testing.T) {
	dir := t.TempDir()
	s := startE2E(t, dir)
	ana := e2eAddMember(t, s, "Ana")
	bia := e2eAddMember(t, s, "Bia")
	files := []e2eFile{{"a.txt", 4, "2026-10-15T10:30:00Z", hashTest}}
	for _, c := range []string{ana, bia} {
		e2ePutBlob(t, s, c, hashTest, "test")
		e2eCreateSnapshot(t, s, c, "Docs", "", files)
	}

	e2eConsole(t, s, "remove-member Ana") // no --yes: nothing happens
	if ids, _ := e2eList(t, s, ana, ""); len(ids) != 1 {
		t.Fatalf("Ana lost data without --yes: %v", ids)
	}

	e2eConsole(t, s, "remove-member Ana --yes")
	e2eExpect(t, s, e2eDo(t, s, "GET", "/v1/snapshots", ana, nil), 401, "UNAUTHORIZED")
	memberDir, err := storage.MemberDir(dir, e2eID(ana))
	if err != nil {
		t.Fatalf("MemberDir: %v", err)
	}
	if _, err := os.Stat(memberDir); !os.IsNotExist(err) {
		t.Errorf("Ana's folder still exists (stat err: %v)", err)
	}

	e2eGetBlob(t, s, bia, hashTest, "test")
	if r := e2eDo(t, s, "GET", "/v1/snapshots/snap_1", bia, nil); r.status != 200 {
		t.Errorf("Bia's snapshot: status %d", r.status)
	}

	newAna := e2eAddMember(t, s, "Ana")
	if e2eID(newAna) == e2eID(ana) {
		t.Errorf("re-registered Ana got the same ID %s", e2eID(ana))
	}
	if ids, raw := e2eList(t, s, newAna, ""); len(ids) != 0 || raw != "[]" {
		t.Errorf("new Ana snapshots = %v (%s), want []", ids, raw)
	}
}

// ---------------------------------------------------------------------------
// Scenario 5: restarting the server
// ---------------------------------------------------------------------------

func TestE2ERestart(t *testing.T) {
	dir := t.TempDir()
	s1 := startE2E(t, dir)
	cred := e2eAddMember(t, s1, "Ana")
	e2ePutBlob(t, s1, cred, hashHello, "hello")
	files := []e2eFile{{"notas.txt", 5, "2026-10-14T09:00:00Z", hashHello}}
	if id := e2eCreateSnapshot(t, s1, cred, "Docs", "", files); id != "snap_1" {
		t.Fatalf("snapshot = %q", id)
	}
	s1.srv.Close()

	s2 := startE2E(t, dir)
	if r := e2eDo(t, s2, "GET", "/v1/snapshots/snap_1", cred, nil); r.status != 200 {
		t.Fatalf("after restart: status %d, body %s", r.status, r.body)
	}
	e2eGetBlob(t, s2, cred, hashHello, "hello")
	if id := e2eCreateSnapshot(t, s2, cred, "Docs", "", files); id != "snap_2" {
		t.Errorf("snapshot after restart = %q, want snap_2", id)
	}
}

// ---------------------------------------------------------------------------
// Scenario 6: big blob and concurrency
// ---------------------------------------------------------------------------

func TestE2EBigAndConcurrent(t *testing.T) {
	s := startE2E(t, t.TempDir())
	cred := e2eAddMember(t, s, "Ana")

	t.Run("big blob", func(t *testing.T) {
		const size = 20 << 20
		h := sha256.New()
		if _, err := io.Copy(h, &e2ePattern{left: size}); err != nil {
			t.Fatal(err)
		}
		hash := hex.EncodeToString(h.Sum(nil))

		// A custom reader has no known length, so the upload is chunked.
		resp, err := e2eRequest(s, "PUT", "/v1/blobs/"+hash, cred, &e2ePattern{left: size})
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 201 {
			t.Fatalf("PUT big blob: status %d", resp.StatusCode)
		}

		resp, err = e2eRequest(s, "GET", "/v1/blobs/"+hash, cred, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("GET big blob: status %d", resp.StatusCode)
		}
		if got := resp.Header.Get("Content-Length"); got != "20971520" {
			t.Errorf("Content-Length = %q, want 20971520", got)
		}
		dl := sha256.New()
		n, err := io.Copy(dl, resp.Body)
		if err != nil || n != size {
			t.Fatalf("downloaded %d bytes, err %v", n, err)
		}
		if got := hex.EncodeToString(dl.Sum(nil)); got != hash {
			t.Errorf("downloaded hash = %s, want %s", got, hash)
		}
	})

	t.Run("concurrent snapshots", func(t *testing.T) {
		e2ePutBlob(t, s, cred, hashTest, "test")
		body, err := json.Marshal(map[string]any{
			"folder_name": "Docs",
			"files":       []e2eFile{{"a.txt", 4, "2026-10-15T10:30:00Z", hashTest}},
		})
		if err != nil {
			t.Fatal(err)
		}
		const n = 10
		resps := make([]e2eResp, n)
		errs := make([]error, n)
		var wg sync.WaitGroup
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				resps[i], errs[i] = e2eRaw(s, "POST", "/v1/snapshots", cred, bytes.NewReader(body))
			}(i)
		}
		wg.Wait()

		seen := map[string]bool{}
		for i := 0; i < n; i++ {
			if errs[i] != nil || resps[i].status != 201 {
				t.Fatalf("request %d: err %v, status %d, body %s", i, errs[i], resps[i].status, resps[i].body)
			}
			var out struct {
				SnapshotID string `json:"snapshot_id"`
			}
			e2eDecode(t, resps[i].body, &out)
			seen[out.SnapshotID] = true
		}
		for i := 1; i <= n; i++ {
			if !seen[fmt.Sprintf("snap_%d", i)] {
				t.Errorf("snap_%d was not created (got %v)", i, seen)
			}
		}
		if ids, _ := e2eList(t, s, cred, ""); len(ids) != n {
			t.Errorf("listed %d snapshots, want %d", len(ids), n)
		}
	})

	t.Run("concurrent uploads of the same blob", func(t *testing.T) {
		const n = 5
		resps := make([]e2eResp, n)
		errs := make([]error, n)
		var wg sync.WaitGroup
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				resps[i], errs[i] = e2eRaw(s, "PUT", "/v1/blobs/"+hashHello, cred, strings.NewReader("hello"))
			}(i)
		}
		wg.Wait()
		for i := 0; i < n; i++ {
			if errs[i] != nil || resps[i].status != 201 {
				t.Errorf("upload %d: err %v, status %d, body %s", i, errs[i], resps[i].status, resps[i].body)
			}
		}
		e2eGetBlob(t, s, cred, hashHello, "hello")
	})
}
