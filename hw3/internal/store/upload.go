package store

import (
	"errors"
	"net/http"

	"github.com/salvsens/kpo_hws/hw3/internal/httpserver"
)

func (s *Store) createSubmission(w http.ResponseWriter, r *http.Request) {
	uploaded, err := httpserver.ReadUpload(w, r, nil)
	if err != nil {
		writeUploadError(w, err)
		return
	}
	defer uploaded.Close()

	file, err := uploaded.File.Open()
	if err != nil {
		writeStorageError(w, err)
		return
	}
	defer closeReadFile(file)

	entry, err := s.save(uploaded.Student, uploaded.AssignmentID, file)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, entry)
}

func writeUploadError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, httpserver.ErrUploadTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "The file or request exceeds the upload limit.")
	case errors.Is(err, httpserver.ErrInvalidUpload):
		writeError(w, http.StatusBadRequest, "invalid_request", "Send a valid student, assignment_id, and one file in multipart/form-data.")
	default:
		writeStorageError(w, err)
	}
}
