package httpserver

import (
	"errors"
	"fmt"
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
	// ErrInvalidUpload indicates that the upload does not match the multipart contract.
	ErrInvalidUpload = errors.New("invalid multipart upload")
	// ErrUploadTooLarge indicates that the file or request exceeds the upload limit.
	ErrUploadTooLarge = errors.New("upload too large")
)

// Upload contains the validated student, assignment ID, and file header.
type Upload struct {
	Student      string
	AssignmentID string
	File         *multipart.FileHeader
	form         *multipart.Form
}

// ReadUpload reads and validates the whole request. If copyTo is not nil, it receives the request bytes.
func ReadUpload(w http.ResponseWriter, r *http.Request, copyTo io.Writer) (Upload, error) {
	form, err := readMultipart(w, r, copyTo)
	if err != nil {
		return Upload{}, err
	}
	result, err := validateUpload(form)
	if err != nil {
		removeUpload(form)
		return Upload{}, err
	}
	return result, nil
}

// Close removes the temporary files of the upload.
func (u Upload) Close() {
	removeUpload(u.form)
}

func readMultipart(w http.ResponseWriter, r *http.Request, copyTo io.Writer) (*multipart.Form, error) {
	if r.ContentLength > api.MaxUploadSize {
		return nil, ErrUploadTooLarge
	}
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		return nil, ErrInvalidUpload
	}
	var body io.Reader = http.MaxBytesReader(w, r.Body, api.MaxUploadSize)
	if copyTo != nil {
		body = io.TeeReader(body, copyTo)
	}
	form, err := multipart.NewReader(body, params["boundary"]).ReadForm(multipartMemory)
	if err != nil {
		return nil, uploadReadError(err)
	}
	// The multipart parser can stop before it reads the whole request body.
	if _, err := io.Copy(io.Discard, body); err != nil {
		removeUpload(form)
		return nil, uploadReadError(err)
	}
	return form, nil
}

func validateUpload(form *multipart.Form) (Upload, error) {
	students := form.Value["student"]
	assignments := form.Value["assignment_id"]
	files := form.File["file"]
	if len(form.Value) != 2 || len(form.File) != 1 || len(students) != 1 || len(assignments) != 1 || len(files) != 1 {
		return Upload{}, ErrInvalidUpload
	}
	if files[0].Size > api.MaxArtifactSize {
		return Upload{}, ErrUploadTooLarge
	}
	student := strings.TrimSpace(students[0])
	if student == "" || !utf8.ValidString(student) || utf8.RuneCountInString(student) > maxStudentLength ||
		!api.ValidAssignmentID(assignments[0]) {
		return Upload{}, ErrInvalidUpload
	}
	return Upload{Student: student, AssignmentID: assignments[0], File: files[0], form: form}, nil
}

func uploadReadError(err error) error {
	_, requestTooLarge := errors.AsType[*http.MaxBytesError](err)
	if requestTooLarge || errors.Is(err, multipart.ErrMessageTooLarge) {
		return fmt.Errorf("%w: %w", ErrUploadTooLarge, err)
	}
	if _, ok := errors.AsType[*os.PathError](err); ok {
		return err
	}
	return fmt.Errorf("%w: %w", ErrInvalidUpload, err)
}

func removeUpload(form *multipart.Form) {
	if err := form.RemoveAll(); err != nil {
		slog.Error("remove temporary upload files", "error", err)
	}
}
