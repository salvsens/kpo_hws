package analyze_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/salvsens/kpo_hws/hw3/internal/analyze"
	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

const (
	submissionID = "0123456789abcdef0123456789abcdef"
	artifactID   = "fedcba9876543210fedcba9876543210"
	reportPath   = "/internal/reports/" + submissionID
	artifactPath = "/internal/submissions/" + submissionID + "/artifacts/" + artifactID
	analysisJSON = `{"artifact_id":"` + artifactID + `","assignment_id":"hw3"}`
)

type transportFunc func(*http.Request) (*http.Response, error)

func (transport transportFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestAnalyzeRequestsArtifactFromStore(t *testing.T) {
	t.Parallel()

	mux := newAnalyzeHandler(t, t.TempDir(), func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.Path != artifactPath {
			t.Errorf("Store request = %s %s, want GET %s", request.Method, request.URL.Path, artifactPath)
		}
		deadline, hasDeadline := request.Context().Deadline()
		if !hasDeadline || time.Until(deadline) > 5*time.Second {
			t.Error("Store request does not have a deadline within 5 seconds")
		}
		return artifactResponse(http.StatusOK, "application/octet-stream", "not a ZIP"), nil
	})

	saved := send(t.Context(), mux, http.MethodPut, reportPath, analysisJSON)

	var report api.BuildReport
	readJSON(t, saved, http.StatusOK, &report)
	if report.SubmissionID != submissionID || report.AssignmentID != "hw3" || report.CheckedAt.IsZero() {
		t.Errorf("PUT report metadata = %+v, want submission %s, assignment hw3 and a timestamp", report, submissionID)
	}
	if report.Status != "failed" || report.Success || len(report.Checks) != 1 || report.Checks[0].ID != "zip_readable" {
		t.Errorf("PUT corrupt ZIP = %+v, want one failed zip_readable check", report)
	}
}

func TestAnalyzeReturnsSavedReportAfterRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	before := newAnalyzeHandler(t, dir, func(_ *http.Request) (*http.Response, error) {
		return artifactResponse(http.StatusOK, "application/octet-stream", "not a ZIP"), nil
	})
	saved := send(t.Context(), before, http.MethodPut, reportPath, analysisJSON)
	if saved.Code != http.StatusOK {
		t.Fatalf("PUT report = %d, %s, want 200", saved.Code, saved.Body)
	}

	var attempts atomic.Int32
	after := newAnalyzeHandler(t, dir, func(_ *http.Request) (*http.Response, error) {
		attempts.Add(1)
		return nil, errors.New("Store is offline")
	})
	found := send(t.Context(), after, http.MethodGet, reportPath, "")
	replay := send(t.Context(), after, http.MethodPut, reportPath, analysisJSON)
	var list []api.BuildReport
	readJSON(t, send(t.Context(), after, http.MethodGet, "/internal/assignments/hw3/reports", ""), http.StatusOK, &list)
	empty := send(t.Context(), after, http.MethodGet, "/internal/assignments/hw4/reports", "")

	for _, response := range []*httptest.ResponseRecorder{found, replay} {
		if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), saved.Body.Bytes()) {
			t.Errorf("report after restart = %d, %s, want 200, %s", response.Code, response.Body, saved.Body)
		}
	}
	if len(list) != 1 || list[0].SubmissionID != submissionID {
		t.Errorf("GET hw3 reports = %+v, want one report for %s", list, submissionID)
	}
	if empty.Code != http.StatusOK || strings.TrimSpace(empty.Body.String()) != "[]" {
		t.Errorf("GET hw4 reports = %d, %s, want 200, []", empty.Code, empty.Body)
	}
	if got := attempts.Load(); got != 0 {
		t.Errorf("Store requests after restart = %d, want 0", got)
	}
}

func TestAnalyzeDoesNotSaveReportOnStoreError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		transport transportFunc
		status    int
		code      string
	}{
		{
			name: "unavailable Store",
			transport: func(_ *http.Request) (*http.Response, error) {
				return nil, errors.New("connection refused")
			},
			status: http.StatusServiceUnavailable,
			code:   "service_unavailable",
		},
		{
			name: "Store timeout",
			transport: func(_ *http.Request) (*http.Response, error) {
				return nil, context.DeadlineExceeded
			},
			status: http.StatusGatewayTimeout,
			code:   "service_timeout",
		},
		{
			name: "missing artifact",
			transport: func(_ *http.Request) (*http.Response, error) {
				return artifactResponse(http.StatusNotFound, "application/json", "{}"), nil
			},
			status: http.StatusBadGateway,
			code:   "upstream_error",
		},
		{
			name: "wrong media type",
			transport: func(_ *http.Request) (*http.Response, error) {
				return artifactResponse(http.StatusOK, "text/html", "<html></html>"), nil
			},
			status: http.StatusBadGateway,
			code:   "upstream_error",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mux := newAnalyzeHandler(t, t.TempDir(), tc.transport)

			fail := send(t.Context(), mux, http.MethodPut, reportPath, analysisJSON)
			found := send(t.Context(), mux, http.MethodGet, reportPath, "")

			var response api.ErrorResponse
			readJSON(t, fail, tc.status, &response)
			if response.Code != tc.code || response.Service != "store" {
				t.Errorf("PUT error = %+v, want code %q and service store", response, tc.code)
			}
			if found.Code != http.StatusNotFound {
				t.Errorf("GET after Store failure = %d, want 404", found.Code)
			}
		})
	}
}

func TestAnalyzeConcurrentRequestsReturnOneReport(t *testing.T) {
	t.Parallel()

	const requests = 2
	var calls atomic.Int32
	ready := make(chan struct{})
	mux := newAnalyzeHandler(t, t.TempDir(), func(request *http.Request) (*http.Response, error) {
		if calls.Add(1) == requests {
			close(ready)
		}
		select {
		case <-ready:
			return artifactResponse(http.StatusOK, "application/octet-stream", "not a ZIP"), nil
		case <-request.Context().Done():
			return nil, request.Context().Err()
		}
	})
	var workers sync.WaitGroup
	responses := make(chan *httptest.ResponseRecorder, requests)

	ctx := t.Context()
	for range requests {
		workers.Go(func() {
			responses <- send(ctx, mux, http.MethodPut, reportPath, analysisJSON)
		})
	}
	workers.Wait()
	first, second := <-responses, <-responses

	if first.Code != http.StatusOK || second.Code != http.StatusOK || !bytes.Equal(first.Body.Bytes(), second.Body.Bytes()) {
		t.Errorf("parallel PUT reports = %d, %s and %d, %s, want two identical reports", first.Code, first.Body, second.Code, second.Body)
	}
	var list []api.BuildReport
	readJSON(t, send(ctx, mux, http.MethodGet, "/internal/assignments/hw3/reports", ""), http.StatusOK, &list)
	if len(list) != 1 {
		t.Errorf("GET reports after parallel PUT = %+v, want one report", list)
	}
}

func newAnalyzeHandler(t *testing.T, directory string, transport transportFunc) http.Handler {
	t.Helper()
	service, err := analyze.New(directory, "http://store.test", transport)
	if err != nil {
		t.Fatalf("analyze.New(%q) = %v, want nil error", directory, err)
	}
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	return mux
}

func artifactResponse(status int, contentType, data string) *http.Response {
	return &http.Response{
		StatusCode:    status,
		Header:        http.Header{"Content-Type": []string{contentType}},
		Body:          io.NopCloser(strings.NewReader(data)),
		ContentLength: int64(len(data)),
	}
}

func send(ctx context.Context, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func readJSON(t *testing.T, response *httptest.ResponseRecorder, status int, dest any) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("response = %d, %s, want status %d", response.Code, response.Body, status)
	}
	if err := json.Unmarshal(response.Body.Bytes(), dest); err != nil {
		t.Fatalf("decode response = %v, want nil error", err)
	}
}
