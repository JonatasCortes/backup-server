package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"backup-server/api"
	"backup-server/console"
)

// SHA-256 of the contents "test", "hello" and the empty content.
const (
	hashTest  = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	hashHello = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	hashEmpty = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

// syncBuffer is a bytes.Buffer safe for use by two goroutines: the console writes
// to it while the test reads it (a plain bytes.Buffer would trigger -race).
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write appends p to the buffer.
func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String returns everything written so far.
func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// newTestApp creates an app over a temporary data folder and returns the folder too.
func newTestApp(t *testing.T) (*app, string) {
	t.Helper()
	dir := t.TempDir()
	a, err := newApp(dir)
	if err != nil {
		t.Fatalf("newApp(%q) failed: %v", dir, err)
	}
	return a, dir
}

// testRequest runs one request against h and returns the recorded response.
func testRequest(t *testing.T, h http.Handler, method, path, credential string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, body)
	if credential != "" {
		req.Header.Set("Authorization", "Member "+credential)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestNewApp_EmptyOrMissingFolder(t *testing.T) {
	cases := map[string]string{
		"empty folder":   t.TempDir(),
		"missing folder": filepath.Join(t.TempDir(), "does-not-exist"),
	}
	for name, dir := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := newApp(dir); err != nil {
				t.Fatalf("newApp returned error: %v", err)
			}
			info, err := os.Stat(filepath.Join(dir, "members"))
			if err != nil || !info.IsDir() {
				t.Fatalf("members folder should exist, stat error: %v", err)
			}
		})
	}
}

func TestNewApp_CorruptedMemberFile(t *testing.T) {
	dir := t.TempDir()
	memberDir := filepath.Join(dir, "members", "m_0123456789abcdef")
	if err := os.MkdirAll(memberDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(memberDir, "member.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := newApp(dir)
	if err == nil {
		t.Fatal("expected an error for a corrupted member.json")
	}
	if !strings.Contains(err.Error(), "loading members") {
		t.Fatalf("error should contain %q, got: %v", "loading members", err)
	}
}

func TestNewApp_CleansInterruptedUploads(t *testing.T) {
	a, dir := newTestApp(t)
	member, _, err := a.members.Add(context.Background(), "Ana")
	if err != nil {
		t.Fatalf("members.Add failed: %v", err)
	}

	tmpDir := filepath.Join(dir, "members", member.ID, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	leftover := filepath.Join(tmpDir, "leftover")
	if err := os.WriteFile(leftover, []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := newApp(dir); err != nil {
		t.Fatalf("second newApp failed: %v", err)
	}
	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Fatalf("leftover file should have been removed, stat error: %v", err)
	}
}

func TestApiDeps_AllFieldsSet(t *testing.T) {
	a, _ := newTestApp(t)
	d := a.apiDeps()
	if d.Auth == nil || d.BlobWriter == nil || d.BlobReader == nil ||
		d.SnapshotCreator == nil || d.SnapshotStore == nil {
		t.Fatalf("apiDeps has a nil field: %+v", d)
	}
}

func TestConsoleDeps_MembersSet(t *testing.T) {
	a, _ := newTestApp(t)
	if a.consoleDeps().Members == nil {
		t.Fatal("consoleDeps().Members is nil")
	}
}

func TestWiring_FullFlowThroughAPI(t *testing.T) {
	a, _ := newTestApp(t)
	member, key, err := a.members.Add(context.Background(), "Ana")
	if err != nil {
		t.Fatalf("members.Add failed: %v", err)
	}
	cred := member.ID + ":" + key
	h := api.NewHandler(a.apiDeps())

	rec := testRequest(t, h, http.MethodPut, "/v1/blobs/"+hashTest, cred, strings.NewReader("test"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("PUT blob: got %d, want 201 (body: %s)", rec.Code, rec.Body)
	}

	body := `{"folder_name":"docs","label":"first","files":[` +
		`{"path":"a.txt","size":4,"mod_time":"2026-01-01T00:00:00Z","hash":"` + hashTest + `"}]}`
	rec = testRequest(t, h, http.MethodPost, "/v1/snapshots", cred, strings.NewReader(body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST snapshot: got %d, want 201 (body: %s)", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "snap_1") {
		t.Fatalf("POST snapshot body should contain snap_1, got: %s", rec.Body)
	}

	rec = testRequest(t, h, http.MethodGet, "/v1/snapshots/snap_1", cred, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET snapshot: got %d, want 200 (body: %s)", rec.Code, rec.Body)
	}

	rec = testRequest(t, h, http.MethodDelete, "/v1/snapshots/snap_1", cred, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE snapshot: got %d, want 204 (body: %s)", rec.Code, rec.Body)
	}
}

func TestWiring_SnapshotWithMissingBlob(t *testing.T) {
	a, _ := newTestApp(t)
	member, key, err := a.members.Add(context.Background(), "Ana")
	if err != nil {
		t.Fatalf("members.Add failed: %v", err)
	}
	cred := member.ID + ":" + key
	h := api.NewHandler(a.apiDeps())

	// hashHello was never uploaded.
	body := `{"folder_name":"docs","label":"first","files":[` +
		`{"path":"a.txt","size":5,"mod_time":"2026-01-01T00:00:00Z","hash":"` + hashHello + `"}]}`
	rec := testRequest(t, h, http.MethodPost, "/v1/snapshots", cred, strings.NewReader(body))
	if rec.Code != http.StatusConflict {
		t.Fatalf("got %d, want 409 (body: %s)", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "MISSING_BLOBS") {
		t.Fatalf("body should contain MISSING_BLOBS, got: %s", rec.Body)
	}
}

func TestWiring_ConsoleAndAPIShareMembers(t *testing.T) {
	a, _ := newTestApp(t)

	var out bytes.Buffer
	c := console.New(a.consoleDeps(), strings.NewReader(""), &out)
	if err := c.Execute(context.Background(), "add-member Ana"); err != nil {
		t.Fatalf("add-member failed: %v", err)
	}

	// The console prints: Credential (shown only once): <ID>:<key>
	match := regexp.MustCompile(`Credential \(shown only once\): (\S+)`).FindStringSubmatch(out.String())
	if match == nil {
		t.Fatalf("console output has no credential: %q", out.String())
	}
	cred := match[1]

	h := api.NewHandler(a.apiDeps())
	rec := testRequest(t, h, http.MethodGet, "/v1/snapshots", cred, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/snapshots with console credential: got %d, want 200 (body: %s)", rec.Code, rec.Body)
	}
}

func TestNewApp_TwiceOnSameFolderKeepsMembers(t *testing.T) {
	first, dir := newTestApp(t)
	member, key, err := first.members.Add(context.Background(), "Ana")
	if err != nil {
		t.Fatalf("members.Add failed: %v", err)
	}
	cred := member.ID + ":" + key

	second, err := newApp(dir)
	if err != nil {
		t.Fatalf("second newApp failed: %v", err)
	}

	h := api.NewHandler(second.apiDeps())
	rec := testRequest(t, h, http.MethodGet, "/v1/snapshots", cred, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("credential from first app rejected by second: got %d (body: %s)", rec.Code, rec.Body)
	}
}

func TestNoRouteReturns501(t *testing.T) {
	a, _ := newTestApp(t)
	member, key, err := a.members.Add(context.Background(), "Ana")
	if err != nil {
		t.Fatalf("members.Add failed: %v", err)
	}
	cred := member.ID + ":" + key
	h := api.NewHandler(a.apiDeps())

	routes := []struct {
		method, path, body string
	}{
		{http.MethodPost, "/v1/backup/propose", `{"hashes":[]}`},
		{http.MethodPut, "/v1/blobs/" + hashTest, "test"},
		{http.MethodPost, "/v1/snapshots", `{"folder_name":"docs","label":"x","files":[]}`},
		{http.MethodGet, "/v1/snapshots", ""},
		{http.MethodGet, "/v1/snapshots/snap_1", ""},
		{http.MethodGet, "/v1/blobs/" + hashTest, ""},
		{http.MethodDelete, "/v1/snapshots/snap_1", ""},
	}
	for _, r := range routes {
		t.Run(r.method+" "+r.path, func(t *testing.T) {
			rec := testRequest(t, h, r.method, r.path, cred, strings.NewReader(r.body))
			if rec.Code == http.StatusNotImplemented {
				t.Fatalf("route answered 501 (body: %s)", rec.Body)
			}
		})
	}
}

func TestRun_HelpPrintsUsageAndReturnsNil(t *testing.T) {
	for _, flagName := range []string{"-h", "--help"} {
		t.Run(flagName, func(t *testing.T) {
			var out bytes.Buffer
			err := run(context.Background(), []string{flagName}, strings.NewReader(""), &out)
			if err != nil {
				t.Fatalf("run(%s) returned %v, want nil", flagName, err)
			}
			if !strings.Contains(out.String(), "Usage: backup-server") {
				t.Errorf("stdout = %q, want the usage text", out.String())
			}
			if strings.Contains(out.String(), "Listening on") {
				t.Errorf("stdout = %q, the server must not start with --help", out.String())
			}
		})
	}
}

func TestRun_InvalidArguments(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unknown flag", []string{"--foo"}, "foo"},
		{"stray argument", []string{"abc"}, `unexpected argument "abc"`},
		{"stray argument after flags", []string{"--addr", "127.0.0.1:0", "abc"}, `unexpected argument "abc"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := run(context.Background(), tt.args, strings.NewReader(""), &bytes.Buffer{})
			if err == nil {
				t.Fatalf("run(%v) returned nil, want an error", tt.args)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestRun_PortInUse(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()

	dir := t.TempDir()
	done := make(chan error, 1)
	go func() {
		done <- run(context.Background(),
			[]string{"--data-dir", dir, "--addr", busy.Addr().String()},
			strings.NewReader(""), &syncBuffer{})
	}()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "listening on") {
			t.Fatalf("error = %v, want one containing %q", err, "listening on")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("run did not return within 2 seconds for a port in use")
	}
}

func TestRun_CorruptedDataDir(t *testing.T) {
	dir := t.TempDir()
	memberDir := filepath.Join(dir, "members", "m_0123456789abcdef")
	if err := os.MkdirAll(memberDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(memberDir, "member.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	err := run(context.Background(), []string{"--data-dir", dir, "--addr", "127.0.0.1:0"},
		strings.NewReader(""), &out)
	if err == nil {
		t.Fatal("run returned nil, want an error for a corrupted member.json")
	}
	if !strings.Contains(err.Error(), "loading members") {
		t.Errorf("error = %q, want it to contain %q", err, "loading members")
	}
	if strings.Contains(out.String(), "Listening on") {
		t.Errorf("stdout = %q, the server must not start with corrupted data", out.String())
	}
}

// startRunInDir runs the server over dataDir on a free port of 127.0.0.1, waits
// for the "Listening on" line and returns the address, the stdout buffer, a
// function that cancels the context and the channel that receives the result of
// run.
func startRunInDir(t *testing.T, dataDir string, stdin io.Reader) (string, *syncBuffer, context.CancelFunc, <-chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	out := &syncBuffer{}
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"--data-dir", dataDir, "--addr", "127.0.0.1:0"}, stdin, out)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			cancel()
			t.Fatalf("run returned before listening: %v (stdout: %q)", err, out.String())
		default:
		}
		if line, _, _ := strings.Cut(out.String(), "\n"); strings.HasPrefix(line, "Listening on ") {
			// "Listening on <address> (data dir: ...)": the address is the third word.
			return strings.Fields(line)[2], out, cancel, done
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	t.Fatalf("no %q line within 5 seconds (stdout: %q)", "Listening on", out.String())
	return "", nil, nil, nil
}

// startRun is startRunInDir over a new temporary data folder. stop cancels the
// context and waits (up to 5 seconds) for run to return nil.
func startRun(t *testing.T, stdin io.Reader) (string, *syncBuffer, func(), <-chan error) {
	t.Helper()
	addr, out, cancel, done := startRunInDir(t, t.TempDir(), stdin)
	return addr, out, newRunStopper(t, cancel, done), done
}

// newRunStopper builds the stop function of startRun. It is safe to call twice,
// and it also runs at the end of the test, so a failing test does not leak the
// server.
func newRunStopper(t *testing.T, cancel context.CancelFunc, done <-chan error) func() {
	t.Helper()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("run returned %v after cancel, want nil", err)
				}
			case <-time.After(5 * time.Second):
				t.Error("run did not return within 5 seconds after cancel")
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

// runServerGetJSON runs a GET against the real server and returns the status and
// the decoded JSON object.
func runServerGetJSON(t *testing.T, addr, path, credential string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, "http://"+addr+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if credential != "" {
		req.Header.Set("Authorization", "Member "+credential)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s failed: %v", path, err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("GET %s: Content-Type = %q, want JSON", path, ct)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("GET %s: body is not JSON: %v", path, err)
	}
	return resp.StatusCode, body
}

func TestRun_ServesTheAPI(t *testing.T) {
	addr, out, _, _ := startRun(t, strings.NewReader(""))

	re := regexp.MustCompile(`^Listening on 127\.0\.0\.1:\d+ \(data dir: .+\)\nType help for the list of commands\.\n`)
	if !re.MatchString(out.String()) {
		t.Errorf("stdout = %q, want the two startup lines first", out.String())
	}

	tests := []struct {
		path       string
		wantStatus int
		wantCode   string
	}{
		{"/v1/snapshots", http.StatusUnauthorized, "UNAUTHORIZED"},
		{"/v1/nada", http.StatusNotFound, "NOT_FOUND"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			status, body := runServerGetJSON(t, addr, tt.path, "")
			if status != tt.wantStatus || body["error"] != tt.wantCode {
				t.Errorf("GET %s = %d %v, want %d with error %q", tt.path, status, body, tt.wantStatus, tt.wantCode)
			}
		})
	}
}

func TestRun_CancelStopsTheServer(t *testing.T) {
	addr, _, stop, _ := startRun(t, strings.NewReader(""))

	stop() // fails the test when run does not return nil within 5 seconds

	if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		conn.Close()
		t.Fatalf("connecting to %s still works after shutdown", addr)
	}
}

func TestRun_ShutdownWaitsForRequestsInProgress(t *testing.T) {
	dir := t.TempDir()
	a, err := newApp(dir)
	if err != nil {
		t.Fatal(err)
	}
	member, key, err := a.members.Add(context.Background(), "Ana")
	if err != nil {
		t.Fatal(err)
	}

	addr, _, cancel, done := startRunInDir(t, dir, strings.NewReader(""))
	defer cancel()

	// The body of the upload is a pipe that is still open.
	pr, pw := io.Pipe()
	req, err := http.NewRequest(http.MethodPut, "http://"+addr+"/v1/blobs/"+hashTest, pr)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Member "+member.ID+":"+key)

	type result struct {
		status int
		err    error
	}
	resCh := make(chan result, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			resCh <- result{err: err}
			return
		}
		resp.Body.Close()
		resCh <- result{status: resp.StatusCode}
	}()

	// The pipe write only returns once the client has read the bytes, which does
	// not mean the server has already started handling the request.
	if _, err := pw.Write([]byte("te")); err != nil {
		t.Fatal(err)
	}
	// Give the server time to accept the connection, read the headers and enter
	// the handler. Without this, Shutdown could find the connection still "new"
	// (not active) and close it right away instead of waiting for it.
	time.Sleep(100 * time.Millisecond)

	cancel()

	// Shutdown has started and must be waiting for the request in progress.
	select {
	case err := <-done:
		t.Fatalf("run returned (%v) while a request was still in progress", err)
	case <-time.After(300 * time.Millisecond):
	}

	if _, err := pw.Write([]byte("st")); err != nil {
		t.Fatal(err)
	}
	pw.Close()

	select {
	case res := <-resCh:
		if res.err != nil || res.status != http.StatusCreated {
			t.Fatalf("upload = %d, %v, want 201", res.status, res.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no response for the upload")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run returned %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not return after the request finished")
	}
}

func TestRun_RestartKeepsMembers(t *testing.T) {
	dir := t.TempDir()
	a, err := newApp(dir)
	if err != nil {
		t.Fatal(err)
	}
	member, key, err := a.members.Add(context.Background(), "Ana")
	if err != nil {
		t.Fatal(err)
	}
	cred := member.ID + ":" + key

	for i := 1; i <= 2; i++ {
		addr, _, cancel, done := startRunInDir(t, dir, strings.NewReader(""))
		stop := newRunStopper(t, cancel, done)

		status, body := runServerGetJSON(t, addr, "/v1/snapshots", cred)
		if status != http.StatusOK {
			t.Fatalf("run %d: GET /v1/snapshots = %d %v, want 200", i, status, body)
		}
		stop()
	}
}

// waitForRunOutput waits (up to 5 seconds) until out contains want.
func waitForRunOutput(t *testing.T, out *syncBuffer, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(out.String(), want) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("stdout never contained %q: %q", want, out.String())
}

func TestRun_ConsoleAndAPIWorkTogether(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	addr, out, _, _ := startRun(t, pr)

	if _, err := io.WriteString(pw, "add-member Ana\n"); err != nil {
		t.Fatal(err)
	}
	waitForRunOutput(t, out, "Credential")

	m := regexp.MustCompile(`Credential \(shown only once\): (\S+)`).FindStringSubmatch(out.String())
	if m == nil {
		t.Fatalf("no credential in stdout: %q", out.String())
	}

	status, body := runServerGetJSON(t, addr, "/v1/snapshots", m[1])
	snapshots, ok := body["snapshots"].([]any)
	if status != http.StatusOK || !ok || len(snapshots) != 0 {
		t.Errorf("GET /v1/snapshots = %d %v, want 200 with {\"snapshots\":[]}", status, body)
	}
}

func TestRun_ServerKeepsRunningAfterTerminalCloses(t *testing.T) {
	// An empty reader ends at once, like a closed terminal: the console stops.
	addr, _, _, done := startRun(t, strings.NewReader(""))

	time.Sleep(100 * time.Millisecond) // time for the console to see the end of input
	select {
	case err := <-done:
		t.Fatalf("run returned (%v) after the terminal closed", err)
	default:
	}

	status, body := runServerGetJSON(t, addr, "/v1/snapshots", "")
	if status != http.StatusUnauthorized || body["error"] != "UNAUTHORIZED" {
		t.Errorf("GET /v1/snapshots = %d %v, want 401 UNAUTHORIZED", status, body)
	}
}
