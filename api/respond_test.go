package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"backup-server/model"
)

type decodeJSONTarget struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func assertRespondError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode, wantMessage string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Errorf("status = %d, want %d", rec.Code, wantStatus)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want %q", got, "application/json")
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body is not a JSON object of strings: %v (body: %q)", err, rec.Body.String())
	}
	want := map[string]string{"error": wantCode, "message": wantMessage}
	if !maps.Equal(got, want) {
		t.Errorf("body = %v, want %v", got, want)
	}
}

func buildJSONBodyOfSize(size int) string {
	const prefix = `{"name":"`
	const suffix = `"}`
	return prefix + strings.Repeat("a", size-len(prefix)-len(suffix)) + suffix
}

func TestWriteError(t *testing.T) {
	rec := httptest.NewRecorder()

	writeError(rec, http.StatusConflict, "SOME_CODE", "some message")

	assertRespondError(t, rec, http.StatusConflict, "SOME_CODE", "some message")
}

func TestWriteJSON(t *testing.T) {
	t.Run("struct", func(t *testing.T) {
		rec := httptest.NewRecorder()
		payload := decodeJSONTarget{Name: "ana", Count: 3}

		writeJSON(rec, http.StatusCreated, payload)

		if rec.Code != http.StatusCreated {
			t.Errorf("status = %d, want %d", rec.Code, http.StatusCreated)
		}
		if got := rec.Header().Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want %q", got, "application/json")
		}
		var got decodeJSONTarget
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("body is not valid JSON: %v", err)
		}
		if got != payload {
			t.Errorf("body = %+v, want %+v", got, payload)
		}
	})

	t.Run("empty list is written as [] and not null", func(t *testing.T) {
		rec := httptest.NewRecorder()

		writeJSON(rec, http.StatusOK, []string{})

		if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
			t.Errorf("body = %q, want %q", got, "[]")
		}
	})

	t.Run("value that cannot be encoded becomes a 500 and writes nothing else", func(t *testing.T) {
		rec := httptest.NewRecorder()

		writeJSON(rec, http.StatusCreated, make(chan int))

		assertRespondError(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR", "internal error")
	})
}

func TestWriteServiceError(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{"unauthorized", model.ErrUnauthorized, http.StatusUnauthorized, "UNAUTHORIZED", "invalid or missing credentials"},
		{"invalid input", model.ErrInvalidInput, http.StatusBadRequest, "INVALID_REQUEST", "invalid request"},
		{"invalid hash", model.ErrInvalidHash, http.StatusBadRequest, "INVALID_HASH", "blob content does not match its hash"},
		{"not found", model.ErrNotFound, http.StatusNotFound, "NOT_FOUND", "resource not found"},
		{"missing blobs", model.ErrMissingBlobs, http.StatusConflict, "MISSING_BLOBS", "snapshot references blobs the server does not have"},
		{"business error without HTTP mapping", model.ErrNameInUse, http.StatusInternalServerError, "INTERNAL_ERROR", "internal error"},
		{"unknown error", errors.New("disk exploded at /srv/data"), http.StatusInternalServerError, "INTERNAL_ERROR", "internal error"},
	}
	for _, tt := range tests {
		variants := []struct {
			suffix string
			err    error
		}{
			{"", tt.err},
			{" wrapped", fmt.Errorf("reading /srv/data/members: %w", tt.err)},
		}
		for _, variant := range variants {
			t.Run(tt.name+variant.suffix, func(t *testing.T) {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, "/v1/snapshots", nil)

				writeServiceError(rec, req, variant.err)

				assertRespondError(t, rec, tt.wantStatus, tt.wantCode, tt.wantMessage)
				for _, internal := range []string{"/srv/data", "disk exploded"} {
					if strings.Contains(rec.Body.String(), internal) {
						t.Errorf("body %q leaks internal detail %q", rec.Body.String(), internal)
					}
				}
			})
		}
	}
}

func TestWriteServiceErrorLogsInternalErrorWithoutCredentials(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	const key = "b3f1c2d4e5f60718293a4b5c6d7e8f90"
	const bodyText = "secret-body-content"
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/snapshots", strings.NewReader(bodyText))
	req.Header.Set("Authorization", "Member m_3f9a1c7e5b2d4a60:"+key)

	writeServiceError(rec, req, errors.New("disk exploded at /srv/data"))

	logged := logs.String()
	for _, want := range []string{"method=GET", "path=/v1/snapshots", "disk exploded at /srv/data"} {
		if !strings.Contains(logged, want) {
			t.Errorf("log %q does not contain %q", logged, want)
		}
	}
	for _, forbidden := range []string{"Authorization", key, bodyText} {
		if strings.Contains(logged, forbidden) {
			t.Errorf("log %q must not contain %q", logged, forbidden)
		}
	}
}

//func TestNotImplemented(t *testing.T) {
//	rec := httptest.NewRecorder()

//	notImplemented(rec)

//	assertRespondError(t, rec, http.StatusNotImplemented, "NOT_IMPLEMENTED", "not implemented")
//}

func TestDecodeJSONSuccess(t *testing.T) {
	tests := []struct {
		name string
		body string
		want decodeJSONTarget
	}{
		{"valid object", `{"name":"ana","count":2}`, decodeJSONTarget{Name: "ana", Count: 2}},
		{"unknown fields are ignored", `{"name":"ana","extra":true}`, decodeJSONTarget{Name: "ana"}},
		{"trailing whitespace is allowed", "{\"name\":\"ana\"}\n", decodeJSONTarget{Name: "ana"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))
			var got decodeJSONTarget

			err := decodeJSON(rec, req, &got)

			if err != nil {
				t.Fatalf("decodeJSON() error = %v, want nil", err)
			}
			if got != tt.want {
				t.Errorf("decoded = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDecodeJSONFailures(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"empty body", ""},
		{"only whitespace", "  \n"},
		{"broken JSON", `{"name":`},
		{"two JSON values", `{} {}`},
		{"garbage after the JSON", `{"name":"ana"} lixo`},
		{"wrong field type", `{"name":5}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))
			var got decodeJSONTarget

			err := decodeJSON(rec, req, &got)

			if !errors.Is(err, model.ErrInvalidInput) {
				t.Errorf("decodeJSON() error = %v, want errors.Is(err, model.ErrInvalidInput)", err)
			}
		})
	}
}

func TestDecodeJSONErrorDoesNotRepeatTheBody(t *testing.T) {
	const secret = "secret-token-123"
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"`+secret+`" oops`))
	var got decodeJSONTarget

	err := decodeJSON(rec, req, &got)

	if err == nil {
		t.Fatal("decodeJSON() error = nil, want an error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("error %q repeats the request body", err.Error())
	}
}

func TestDecodeJSONBodyLimit(t *testing.T) {
	const limit = 32 << 20
	tests := []struct {
		name    string
		size    int
		wantErr bool
	}{
		{"body exactly at the limit is accepted", limit, false},
		{"body one byte over the limit is refused", limit + 1, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(buildJSONBodyOfSize(tt.size)))
			var got decodeJSONTarget

			err := decodeJSON(rec, req, &got)

			if tt.wantErr {
				if !errors.Is(err, model.ErrInvalidInput) {
					t.Errorf("decodeJSON() error = %v, want errors.Is(err, model.ErrInvalidInput)", err)
				}
				return
			}
			if err != nil {
				t.Errorf("decodeJSON() error = %v, want nil", err)
			}
		})
	}
}
