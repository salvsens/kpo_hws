package store

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

const (
	// submissionIDKey identifies the submission ID in a request path.
	submissionIDKey = "submission_id"
	// contentTypeHeader gives the media type of an HTTP response.
	contentTypeHeader = "Content-Type"
)

// RegisterRoutes adds the internal Store routes to mux.
func (s *Store) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /internal/submissions", s.createSubmission)
	mux.HandleFunc("GET /internal/submissions/{submission_id}", s.getSubmission)
	mux.HandleFunc("GET /internal/submissions/{submission_id}/artifacts/{artifact_id}", s.getArtifact)
	mux.HandleFunc("GET /internal/assignments/{assignment_id}/submissions", s.listSubmissions)
}

func (s *Store) getSubmission(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(submissionIDKey)
	if !api.ValidResourceID(id) {
		writeError(w, http.StatusBadRequest, "invalid_request", "The submission ID has an incorrect format.")
		return
	}
	entry, err := s.get(id)
	if errors.Is(err, fs.ErrNotExist) {
		writeError(w, http.StatusNotFound, "submission_not_found", "The submission does not exist.")
		return
	}
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func (s *Store) getArtifact(w http.ResponseWriter, r *http.Request) {
	submissionID := r.PathValue(submissionIDKey)
	artifactID := r.PathValue("artifact_id")
	if !api.ValidResourceID(submissionID) || !api.ValidResourceID(artifactID) {
		writeError(w, http.StatusBadRequest, "invalid_request", "The submission or artifact ID has an incorrect format.")
		return
	}
	file, err := s.openArtifact(submissionID, artifactID)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errArtifactNotFound) {
		writeError(w, http.StatusNotFound, "artifact_not_found", "The submission has no artifact with this ID.")
		return
	}
	if err != nil {
		writeStorageError(w, err)
		return
	}
	defer closeReadFile(file)

	w.Header().Set(contentTypeHeader, "application/octet-stream")
	http.ServeContent(w, r, "", time.Time{}, file)
}

func (s *Store) listSubmissions(w http.ResponseWriter, r *http.Request) {
	assignmentID := r.PathValue("assignment_id")
	if !api.ValidAssignmentID(assignmentID) {
		writeError(w, http.StatusBadRequest, "invalid_request", "The assignment ID has an incorrect format.")
		return
	}
	entries, err := s.list(assignmentID)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func writeStorageError(w http.ResponseWriter, err error) {
	slog.Error("access submission storage", "error", err)
	writeError(w, http.StatusInternalServerError, "storage_error", "Store could not complete the operation.")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, api.ErrorResponse{Code: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set(contentTypeHeader, "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Error("send JSON response", "error", err)
	}
}
