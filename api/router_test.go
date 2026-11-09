package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"backup-server/model"
)

const routerTestHash = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"

type stubBlobWriter struct{}

func (stubBlobWriter) Put(ctx context.Context, memberID, hash string, data io.Reader) error {
	return nil
}

func (stubBlobWriter) Missing(ctx context.Context, memberID string, hashes []string) ([]string, error) {
	return []string{}, nil
}

type stubSnapshotCreator struct{}

func (stubSnapshotCreator) Create(ctx context.Context, memberID, folderName, label string, files []model.FileEntry) (model.SnapshotSummary, error) {
	return model.SnapshotSummary{}, nil
}

type stubBlobReader struct{}

func (stubBlobReader) Open(ctx context.Context, memberID, hash string) (io.ReadCloser, int64, error) {
	return io.NopCloser(strings.NewReader("")), 0, nil
}

type stubSnapshotStore struct{}

func (stubSnapshotStore) List(ctx context.Context, memberID, folder string) ([]model.SnapshotSummary, error) {
	return []model.SnapshotSummary{}, nil
}

func (stubSnapshotStore) Get(ctx context.Context, memberID, snapshotID string) (model.Snapshot, error) {
	return model.Snapshot{}, nil
}

func (stubSnapshotStore) Delete(ctx context.Context, memberID, snapshotID string) error {
	return nil
}

type routerTestRequest struct {
	name   string
	method string
	path   string
}

func newRouterTestHandler(auth Authenticator) http.Handler {
	return NewHandler(Deps{
		Auth:            auth,
		BlobWriter:      stubBlobWriter{},
		SnapshotCreator: stubSnapshotCreator{},
		BlobReader:      stubBlobReader{},
		SnapshotStore:   stubSnapshotStore{},
	})
}

func serveRouterTestRequest(handler http.Handler, method, path string, withCredential bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if withCredential {
		req.Header.Set("Authorization", "Member "+authTestMemberID+":"+authTestMemberKey)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func routerTestProtocolRoutes() []routerTestRequest {
	return []routerTestRequest{
		{"propose", http.MethodPost, "/v1/backup/propose"},
		{"put blob", http.MethodPut, "/v1/blobs/" + routerTestHash},
		{"create snapshot", http.MethodPost, "/v1/snapshots"},
		{"list snapshots", http.MethodGet, "/v1/snapshots"},
		{"get snapshot", http.MethodGet, "/v1/snapshots/snap_1"},
		{"get blob", http.MethodGet, "/v1/blobs/" + routerTestHash},
		{"delete snapshot", http.MethodDelete, "/v1/snapshots/snap_1"},
	}
}

func TestNewHandlerRegistersEveryProtocolRoute(t *testing.T) {
	for _, route := range routerTestProtocolRoutes() {
		t.Run(route.name, func(t *testing.T) {
			auth := &fakeAuth{member: model.Member{ID: authTestMemberID}}
			handler := newRouterTestHandler(auth)

			rec := serveRouterTestRequest(handler, route.method, route.path, true)

			if rec.Code == http.StatusNotFound || rec.Code == http.StatusUnauthorized {
				t.Errorf("%s %s: status = %d, want the route to exist and accept the credential",
					route.method, route.path, rec.Code)
			}
			if auth.calls != 1 {
				t.Errorf("Authenticate was called %d times, want 1", auth.calls)
			}
		})
	}
}

func TestNewHandlerRequiresCredentialOnEveryProtocolRoute(t *testing.T) {
	for _, route := range routerTestProtocolRoutes() {
		t.Run(route.name, func(t *testing.T) {
			auth := &fakeAuth{member: model.Member{ID: authTestMemberID}}
			handler := newRouterTestHandler(auth)

			rec := serveRouterTestRequest(handler, route.method, route.path, false)

			assertRespondError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED", "invalid or missing credentials")
			if auth.calls != 0 {
				t.Errorf("Authenticate was called %d times, want 0", auth.calls)
			}
		})
	}
}

func TestNewHandlerAnswersNotFoundInProtocolFormat(t *testing.T) {
	unknownRequests := []routerTestRequest{
		{"unknown path", http.MethodGet, "/v1/nada"},
		{"root", http.MethodGet, "/"},
		{"path without version", http.MethodGet, "/snapshots"},
		{"wrong method on snapshots", http.MethodPatch, "/v1/snapshots"},
		{"wrong method on blob", http.MethodPost, "/v1/blobs/" + routerTestHash},
		{"wrong method on snapshot", http.MethodPut, "/v1/snapshots/snap_1"},
		{"wrong method on propose", http.MethodGet, "/v1/backup/propose"},
	}
	credentials := []struct {
		name string
		sent bool
	}{
		{"without credential", false},
		{"with credential", true},
	}
	for _, request := range unknownRequests {
		for _, credential := range credentials {
			t.Run(request.name+" "+credential.name, func(t *testing.T) {
				auth := &fakeAuth{member: model.Member{ID: authTestMemberID}}
				handler := newRouterTestHandler(auth)

				rec := serveRouterTestRequest(handler, request.method, request.path, credential.sent)

				assertRespondError(t, rec, http.StatusNotFound, "NOT_FOUND", "resource not found")
				if auth.calls != 0 {
					t.Errorf("Authenticate was called %d times, want 0 (unknown routes need no authentication)", auth.calls)
				}
			})
		}
	}
}
