package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"backup-server/model"
)

const maxJSONBodyBytes = 32 << 20

type errorBody struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

// writeJSON writes v as a JSON response with the given status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		slog.Error("encoding response", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// writeError writes the protocol's error body with the given status and code.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorBody{Error: code, Message: message})
}

// writeServiceError translates a system error into the matching HTTP error.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid or missing credentials")
	case errors.Is(err, model.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid request")
	case errors.Is(err, model.ErrInvalidHash):
		writeError(w, http.StatusBadRequest, "INVALID_HASH", "blob content does not match its hash")
	case errors.Is(err, model.ErrNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", "resource not found")
	case errors.Is(err, model.ErrMissingBlobs):
		writeError(w, http.StatusConflict, "MISSING_BLOBS", "snapshot references blobs the server does not have")
	default:
		slog.Error("internal error", "method", r.Method, "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal error")
	}
}

// notImplemented writes the 501 response used by routes that are not done yet.
//func notImplemented(w http.ResponseWriter) {
//	writeError(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "not implemented")
//}

// decodeJSON reads the request body as one JSON value, up to 32 MiB. Every
// failure satisfies errors.Is(err, model.ErrInvalidInput).
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBodyBytes))
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("decoding request body: %w", model.ErrInvalidInput)
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("checking end of request body: %w", model.ErrInvalidInput)
	}
	return nil
}
