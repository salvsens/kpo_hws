package store

import (
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

const (
	// multipartMemory is the amount of uploaded file data to keep in memory.
	multipartMemory = 1024 * 1024
	// maxStudentLength is the maximum number of characters in a student name or ID.
	maxStudentLength = 120
)

var (
	errInvalidUpload  = errors.New("invalid multipart upload")
	errUploadTooLarge = errors.New("upload too large")
)

type upload struct {
	student      string
	assignmentID string
	file         *multipart.FileHeader
}

func (s *Store) createSubmission(w http.ResponseWriter, r *http.Request) {
	form, err := readMultipart(w, r)
	if err != nil {
		writeUploadError(w, err)
		return
	}
	defer removeUpload(form)

	uploaded, err := validateUpload(form)
	if err != nil {
		writeUploadError(w, err)
		return
	}
	file, err := uploaded.file.Open()
	if err != nil {
		writeStorageError(w, err)
		return
	}
	defer closeReadFile(file)

	entry, err := s.save(uploaded.student, uploaded.assignmentID, file)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, entry)
}

func readMultipart(w http.ResponseWriter, r *http.Request) (*multipart.Form, error) {
	if r.ContentLength > api.MaxUploadSize {
		return nil, errUploadTooLarge
	}
	mediaType, params, err := mime.ParseMediaType(r.Header.Get(contentTypeHeader))
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		return nil, errInvalidUpload
	}
	body := http.MaxBytesReader(w, r.Body, api.MaxUploadSize)
	form, err := multipart.NewReader(body, params["boundary"]).ReadForm(multipartMemory)
	if err != nil {
		return nil, err
	}
	// The multipart parser can stop before it reads the whole request body.
	if _, err := io.Copy(io.Discard, body); err != nil {
		removeUpload(form)
		return nil, err
	}
	return form, nil
}

func validateUpload(form *multipart.Form) (upload, error) {
	students := form.Value["student"]
	assignments := form.Value["assignment_id"]
	files := form.File["file"]
	if len(form.Value) != 2 || len(form.File) != 1 || len(students) != 1 || len(assignments) != 1 || len(files) != 1 {
		return upload{}, errInvalidUpload
	}
	if files[0].Size > api.MaxArtifactSize {
		return upload{}, errUploadTooLarge
	}
	student := strings.TrimSpace(students[0])
	if student == "" || !utf8.ValidString(student) || utf8.RuneCountInString(student) > maxStudentLength ||
		!api.ValidAssignmentID(assignments[0]) {
		return upload{}, errInvalidUpload
	}
	return upload{student: student, assignmentID: assignments[0], file: files[0]}, nil
}

func writeUploadError(w http.ResponseWriter, err error) {
	_, requestTooLarge := errors.AsType[*http.MaxBytesError](err)
	if requestTooLarge || errors.Is(err, errUploadTooLarge) || errors.Is(err, multipart.ErrMessageTooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "The file or request exceeds the upload limit.")
		return
	}
	if _, ok := errors.AsType[*os.PathError](err); ok {
		writeStorageError(w, err)
		return
	}
	writeError(w, http.StatusBadRequest, "invalid_request", "Send a valid student, assignment_id, and one file in multipart/form-data.")
}

func removeUpload(form *multipart.Form) {
	if err := form.RemoveAll(); err != nil {
		slog.Error("remove temporary upload files", "error", err)
	}
}
