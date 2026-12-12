package store_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
	"github.com/salvsens/kpo_hws/hw3/internal/store"
)

func TestStoreReadsSavedSubmissionAfterRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	before := newStoreHandler(t, dir)
	artifact := []byte{0x00, 0x50, 0x4b, 0xff, 0x0d, 0x0a}
	var created api.Submission
	readJSON(t, record(before, newUpload(t, " Анна Смирнова ", "hw3", artifact)), http.StatusCreated, &created)
	readJSON(t, record(before, newUpload(t, "Анна Смирнова", "hw4", []byte{})), http.StatusCreated, &api.Submission{})

	after := newStoreHandler(t, dir)
	path := "/internal/submissions/" + created.SubmissionID
	var found api.Submission
	readJSON(t, get(t, after, path), http.StatusOK, &found)
	file := get(t, after, path+"/artifacts/"+created.ArtifactID)
	var list []api.Submission
	readJSON(t, get(t, after, "/internal/assignments/hw3/submissions"), http.StatusOK, &list)

	if created.Student != "Анна Смирнова" || created.AssignmentID != "hw3" || created.SubmittedAt.IsZero() {
		t.Errorf("create submission = %+v, want student Анна Смирнова, assignment hw3 and a timestamp", created)
	}
	if !api.ValidResourceID(created.SubmissionID) || !api.ValidResourceID(created.ArtifactID) {
		t.Errorf("create submission IDs = %q and %q, want lowercase hexadecimal IDs", created.SubmissionID, created.ArtifactID)
	}
	if found != created {
		t.Errorf("GET %s = %+v, want %+v", path, found, created)
	}
	if file.Code != http.StatusOK || !bytes.Equal(file.Body.Bytes(), artifact) {
		t.Errorf("GET artifact = %d, %x, want 200, %x", file.Code, file.Body.Bytes(), artifact)
	}
	if contentType := file.Header().Get("Content-Type"); contentType != "application/octet-stream" {
		t.Errorf("GET artifact Content-Type = %q, want application/octet-stream", contentType)
	}
	if len(list) != 1 || list[0] != created {
		t.Errorf("GET assignment submissions = %+v, want one submission %+v", list, created)
	}
	wrongArtifact := get(t, after, path+"/artifacts/"+strings.Repeat("0", 32))
	if wrongArtifact.Code != http.StatusNotFound {
		t.Errorf("GET with the wrong artifact ID = %d, want 404", wrongArtifact.Code)
	}
}

func TestStoreValidatesUploads(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		student      string
		assignmentID string
		fileSize     int
		trailingSize int
		want         int
	}{
		{
			name:         "missing file",
			student:      "Anna",
			assignmentID: "hw3",
			fileSize:     -1,
			want:         http.StatusBadRequest,
		},
		{
			name:         "blank student",
			student:      "  ",
			assignmentID: "hw3",
			fileSize:     1,
			want:         http.StatusBadRequest,
		},
		{
			name:         "invalid assignment ID",
			student:      "Anna",
			assignmentID: "-hw3",
			fileSize:     1,
			want:         http.StatusBadRequest,
		},
		{
			name:         "file at the limit",
			student:      "Anna",
			assignmentID: "hw3",
			fileSize:     20 * 1024 * 1024,
			want:         http.StatusCreated,
		},
		{
			name:         "file over the limit",
			student:      "Anna",
			assignmentID: "hw3",
			fileSize:     20*1024*1024 + 1,
			want:         http.StatusRequestEntityTooLarge,
		},
		{
			name:         "request over the limit without Content-Length",
			student:      "Anna",
			assignmentID: "hw3",
			fileSize:     1,
			trailingSize: 21 * 1024 * 1024,
			want:         http.StatusRequestEntityTooLarge,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mux := newStoreHandler(t, t.TempDir())
			var artifact []byte
			if tc.fileSize >= 0 {
				artifact = bytes.Repeat([]byte{0xa5}, tc.fileSize)
			}
			request := newUpload(t, tc.student, tc.assignmentID, artifact)
			if tc.trailingSize > 0 {
				request.Body = io.NopCloser(io.MultiReader(request.Body, strings.NewReader(strings.Repeat("x", tc.trailingSize))))
				request.ContentLength = -1
			}

			response := record(mux, request)

			if response.Code != tc.want {
				t.Fatalf("POST upload = %d, want %d. Body: %s", response.Code, tc.want, response.Body)
			}
			if tc.want != http.StatusCreated {
				list := get(t, mux, "/internal/assignments/hw3/submissions")
				if list.Code != http.StatusOK || strings.TrimSpace(list.Body.String()) != "[]" {
					t.Errorf("GET assignments after rejected upload = %d, %s, want 200, []", list.Code, list.Body)
				}
			}
		})
	}
}

func newStoreHandler(t *testing.T, dir string) http.Handler {
	t.Helper()
	stor, err := store.New(dir)
	if err != nil {
		t.Fatalf("store.New(%q) = %v, want nil error", dir, err)
	}
	mux := http.NewServeMux()
	stor.RegisterRoutes(mux)
	return mux
}

func newUpload(t *testing.T, student, assignmentID string, artifact []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("student", student); err != nil {
		t.Fatalf("WriteField(student) = %v, want nil", err)
	}
	if err := form.WriteField("assignment_id", assignmentID); err != nil {
		t.Fatalf("WriteField(assignment_id) = %v, want nil", err)
	}
	if artifact != nil {
		part, err := form.CreateFormFile("file", "work.zip")
		if err != nil {
			t.Fatalf("CreateFormFile(file) = %v, want nil", err)
		}
		if _, err := part.Write(artifact); err != nil {
			t.Fatalf("Write artifact = %v, want nil", err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatalf("Close multipart = %v, want nil", err)
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/internal/submissions", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	return request
}

func record(handler http.Handler, request *http.Request) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func get(t *testing.T, handler http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	return record(handler, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
}

func readJSON(t *testing.T, response *httptest.ResponseRecorder, status int, dest any) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("response = %d, %s, want status %d", response.Code, response.Body, status)
	}
	if err := json.Unmarshal(response.Body.Bytes(), dest); err != nil {
		t.Fatalf("decode response = %v, want nil", err)
	}
}
