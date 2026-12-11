package gateway_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
	"github.com/salvsens/kpo_hws/hw3/internal/gateway"
)

const (
	submissionID = "0123456789abcdef0123456789abcdef"
	artifactID   = "fedcba9876543210fedcba9876543210"
	reportPath   = "/submissions/" + submissionID + "/report"
	analysisPath = "/internal/reports/" + submissionID
	summaryPath  = "/assignments/hw3/reports"
	storeUpload  = "POST store.test/internal/submissions"
	storeList    = "GET store.test/internal/assignments/hw3/submissions"
	analyzeList  = "GET analyze.test/internal/assignments/hw3/reports"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (transport transportFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

type exchange struct {
	request  string
	status   int
	response any
	err      error
	wantBody string
}

func TestGatewayReturnsFailedReportWithCreatedStatus(t *testing.T) {
	t.Parallel()

	upload, contentType := multipartUpload(t, []byte("not a ZIP"))
	mux := gatewayWithResponses(t,
		exchange{
			request:  storeUpload,
			status:   http.StatusCreated,
			response: submission(submissionID),
			wantBody: string(upload),
		},
		exchange{
			request:  "PUT analyze.test" + analysisPath,
			status:   http.StatusOK,
			response: buildReport(submissionID, false),
			wantBody: `{"artifact_id":"` + artifactID + `","assignment_id":"hw3"}`,
		},
		exchange{
			request:  "GET analyze.test" + analysisPath,
			status:   http.StatusOK,
			response: buildReport(submissionID, false),
		},
	)

	var created api.SubmissionResult
	decode(t, send(t, mux, http.MethodPost, "/submissions", contentType, bytes.NewReader(upload)), http.StatusCreated, &created)
	var report api.BuildReport
	decode(t, send(t, mux, http.MethodGet, reportPath, "", nil), http.StatusOK, &report)

	if created.Submission.SubmissionID != submissionID || created.ViewURL != reportPath+"/view" {
		t.Errorf("POST submission = %+v, want saved submission %s with view URL", created, submissionID)
	}
	if created.Report.Status != "failed" || report.Status != "failed" || report.Success {
		t.Errorf("POST and GET reports = %+v and %+v, want failed reports", created.Report, report)
	}
}

func TestGatewayRetriesSavedSubmissionByID(t *testing.T) {
	t.Parallel()

	upload, contentType := multipartUpload(t, []byte("artifact"))
	mux := gatewayWithResponses(t,
		exchange{
			request:  storeUpload,
			status:   http.StatusCreated,
			response: submission(submissionID),
			wantBody: string(upload),
		},
		exchange{
			request:  "PUT analyze.test" + analysisPath,
			wantBody: `{"artifact_id":"` + artifactID + `","assignment_id":"hw3"}`,
			err:      errors.New("connection refused"),
		},
		exchange{
			request:  "GET store.test/internal/submissions/" + submissionID,
			status:   http.StatusOK,
			response: submission(submissionID),
		},
		exchange{
			request:  "PUT analyze.test" + analysisPath,
			status:   http.StatusOK,
			response: buildReport(submissionID, true),
			wantBody: `{"artifact_id":"` + artifactID + `","assignment_id":"hw3"}`,
		},
	)

	var problem api.ErrorResponse
	decode(t, send(t, mux, http.MethodPost, "/submissions", contentType, bytes.NewReader(upload)), http.StatusServiceUnavailable, &problem)
	var retried api.SubmissionResult
	decode(t, send(t, mux, http.MethodPost, "/submissions/"+submissionID+"/analyze", "", nil), http.StatusOK, &retried)

	if problem.Code != "service_unavailable" || problem.Service != "analyze" || problem.SubmissionID != submissionID {
		t.Errorf("POST submission failure = %+v, want Analyze unavailable with submission ID", problem)
	}
	if retried.Report.Status != "passed" || retried.Report.SubmissionID != submissionID || !retried.Report.Success {
		t.Errorf("retry report = %+v, want a passed report for %s", retried.Report, submissionID)
	}
}

func TestGatewayAttributesTimeoutsBeforeAndAfterSave(t *testing.T) {
	t.Parallel()

	t.Run("Store response lost before confirmation", func(t *testing.T) {
		t.Parallel()
		upload, contentType := multipartUpload(t, []byte("artifact"))
		mux := gatewayWithResponses(t, exchange{
			request:  storeUpload,
			err:      context.DeadlineExceeded,
			wantBody: string(upload),
		})

		var problem api.ErrorResponse
		decode(t, send(t, mux, http.MethodPost, "/submissions", contentType, bytes.NewReader(upload)), http.StatusGatewayTimeout, &problem)

		if problem.Code != "service_timeout" || problem.Service != "store" || problem.SubmissionID != "" {
			t.Errorf("POST submission failure = %+v, want Store timeout without an ID", problem)
		}
		if !strings.Contains(problem.Message, "did not confirm the save") {
			t.Errorf("POST error message = %q, want uncertain save outcome", problem.Message)
		}
	})
	t.Run("Analyze reports a Store timeout after save", func(t *testing.T) {
		t.Parallel()
		upload, contentType := multipartUpload(t, []byte("artifact"))
		mux := gatewayWithResponses(t,
			exchange{
				request:  storeUpload,
				status:   http.StatusCreated,
				response: submission(submissionID),
				wantBody: string(upload),
			},
			exchange{
				request: "PUT analyze.test" + analysisPath,
				status:  http.StatusGatewayTimeout,
				response: api.ErrorResponse{
					Code:    "service_timeout",
					Message: "Store did not respond in time.",
					Service: "store",
				},
				wantBody: `{"artifact_id":"` + artifactID + `","assignment_id":"hw3"}`,
			},
		)

		var problem api.ErrorResponse
		decode(t, send(t, mux, http.MethodPost, "/submissions", contentType, bytes.NewReader(upload)), http.StatusGatewayTimeout, &problem)

		if problem.Code != "service_timeout" || problem.Service != "store" || problem.SubmissionID != submissionID {
			t.Errorf("POST submission failure = %+v, want Store timeout with saved submission ID", problem)
		}
	})
}

func TestGatewaySummaryIncludesMissingAndSortsSubmissions(t *testing.T) {
	t.Parallel()

	passed := submission(submissionID)
	failed := submission(strings.Repeat("a", 32))
	missing := submission(strings.Repeat("b", 32))
	missing.SubmittedAt = missing.SubmittedAt.Add(time.Second)
	mux := gatewayWithResponses(t,
		exchange{
			request:  storeList,
			status:   http.StatusOK,
			response: []api.Submission{failed, passed, missing},
		},
		exchange{
			request: analyzeList,
			status:  http.StatusOK,
			response: []api.BuildReport{
				buildReport(failed.SubmissionID, false),
				buildReport(passed.SubmissionID, true),
				buildReport(strings.Repeat("c", 32), true),
			},
		},
	)

	var summary api.AssignmentReports
	decode(t, send(t, mux, http.MethodGet, summaryPath, "", nil), http.StatusOK, &summary)

	want := api.ReportCounts{Total: 3, Passed: 1, Failed: 1, ReportMissing: 1}
	if summary.Counts != want || len(summary.Submissions) != 3 {
		t.Fatalf("summary = %+v, want counts %+v and three submissions", summary, want)
	}
	first, second, third := summary.Submissions[0], summary.Submissions[1], summary.Submissions[2]
	if first.Submission.SubmissionID != missing.SubmissionID || first.Status != "report_missing" || first.Success != nil || first.ReportURL != nil {
		t.Errorf("summary first entry = %+v, want newest submission with null success and report URL", first)
	}
	if second.Submission.SubmissionID != passed.SubmissionID || second.Success == nil || !*second.Success || second.ReportURL == nil || *second.ReportURL != reportPath {
		t.Errorf("summary second entry = %+v, want passed submission with report link", second)
	}
	if third.Submission.SubmissionID != failed.SubmissionID || third.Success == nil || *third.Success {
		t.Errorf("summary third entry = %+v, want failed submission with false success", third)
	}
}

func TestGatewayDoesNotReturnPartialSummary(t *testing.T) {
	t.Parallel()

	mux := gatewayWithResponses(t,
		exchange{
			request:  storeList,
			status:   http.StatusOK,
			response: []api.Submission{submission(submissionID)},
		},
		exchange{
			request: analyzeList,
			err:     errors.New("connection refused"),
		},
	)

	var problem api.ErrorResponse
	response := send(t, mux, http.MethodGet, summaryPath, "", nil)
	decode(t, response, http.StatusServiceUnavailable, &problem)

	if problem.Service != "analyze" || strings.Contains(response.Body.String(), `"submissions"`) {
		t.Errorf("GET summary = %s, want only an Analyze error", response.Body)
	}
}

func TestGatewayRejectsInvalidStoreResponse(t *testing.T) {
	t.Parallel()

	upload, contentType := multipartUpload(t, []byte("artifact"))
	mux := gatewayWithResponses(t, exchange{
		request:  storeUpload,
		status:   http.StatusCreated,
		response: api.Submission{SubmissionID: "invalid"},
		wantBody: string(upload),
	})

	var problem api.ErrorResponse
	decode(t, send(t, mux, http.MethodPost, "/submissions", contentType, bytes.NewReader(upload)), http.StatusBadGateway, &problem)

	if problem.Code != "upstream_error" || problem.Service != "store" || problem.SubmissionID != "" {
		t.Errorf("POST with invalid Store response = %+v, want upstream error without confirmed ID", problem)
	}
}

func TestGatewayValidatesUploadBeforeCallingStore(t *testing.T) {
	t.Parallel()

	t.Run("missing file", func(t *testing.T) {
		t.Parallel()
		upload, contentType := multipartUpload(t, nil)
		mux := gatewayWithResponses(t)

		var problem api.ErrorResponse
		decode(t, send(t, mux, http.MethodPost, "/submissions", contentType, bytes.NewReader(upload)), http.StatusBadRequest, &problem)

		if problem.Code != "invalid_request" {
			t.Errorf("POST without file = %+v, want invalid_request", problem)
		}
	})
	t.Run("oversized request without Content-Length", func(t *testing.T) {
		t.Parallel()
		upload, contentType := multipartUpload(t, []byte("artifact"))
		body := io.MultiReader(bytes.NewReader(upload), strings.NewReader(strings.Repeat("x", 21*1024*1024)))
		mux := gatewayWithResponses(t)

		var problem api.ErrorResponse
		decode(t, send(t, mux, http.MethodPost, "/submissions", contentType, body), http.StatusRequestEntityTooLarge, &problem)

		if problem.Code != "payload_too_large" {
			t.Errorf("POST oversized request = %+v, want payload_too_large", problem)
		}
	})
}

func gatewayWithResponses(t *testing.T, exchanges ...exchange) http.Handler {
	t.Helper()
	var next int
	transport := transportFunc(func(r *http.Request) (*http.Response, error) {
		t.Helper()
		actual := r.Method + " " + r.URL.Host + r.URL.Path
		if next >= len(exchanges) {
			t.Fatalf("unexpected upstream request %s", actual)
		}
		expected := exchanges[next]
		next++
		if expected.request != actual {
			t.Fatalf("upstream request = %s, want %s", actual, expected.request)
		}
		checkUpstreamRequest(t, r, expected.wantBody)
		if expected.err != nil {
			return nil, expected.err
		}
		body, err := json.Marshal(expected.response)
		if err != nil {
			t.Fatalf("marshal fixture for %s: %v", actual, err)
		}
		return &http.Response{
			StatusCode: expected.status,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(bytes.NewReader(body)),
		}, nil
	})
	t.Cleanup(func() {
		if next != len(exchanges) {
			t.Errorf("upstream request count = %d, want %d", next, len(exchanges))
		}
	})
	gw, err := gateway.New("http://store.test", "http://analyze.test", transport)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	mux := http.NewServeMux()
	gw.RegisterRoutes(mux)
	return mux
}

func checkUpstreamRequest(t *testing.T, request *http.Request, wantBody string) {
	t.Helper()
	timeout := 5 * time.Second
	if request.URL.Host == "analyze.test" {
		timeout = 10 * time.Second
	}
	if deadline, ok := request.Context().Deadline(); !ok || time.Until(deadline) > timeout {
		t.Errorf("request to %s has no deadline within %s", request.URL.Host, timeout)
	}
	if request.Method == http.MethodPost && request.GetBody != nil {
		t.Error("Store POST must not provide a replayable body")
	}
	if request.Body == nil {
		if wantBody != "" {
			t.Errorf("request to %s has no body", request.URL)
		}
		return
	}
	data, err := io.ReadAll(request.Body)
	if err != nil {
		t.Fatalf("read request to %s: %v", request.URL, err)
	}
	if err := request.Body.Close(); err != nil {
		t.Fatalf("close request to %s: %v", request.URL, err)
	}
	if string(data) != wantBody {
		t.Errorf("request body = %q, want %q", data, wantBody)
	}
}

func submission(id string) api.Submission {
	return api.Submission{
		SubmissionID: id,
		Student:      "Anna",
		AssignmentID: "hw3",
		SubmittedAt:  time.Date(2026, time.December, 11, 12, 0, 0, 0, time.UTC),
		ArtifactID:   artifactID,
	}
}

func buildReport(id string, passed bool) api.BuildReport {
	status := "failed"
	if passed {
		status = "passed"
	}
	return api.BuildReport{
		SubmissionID: id,
		AssignmentID: "hw3",
		CheckedAt:    time.Date(2026, time.December, 11, 12, 0, 1, 0, time.UTC),
		Status:       status,
		Success:      passed,
		Checks:       []api.CheckResult{{ID: "zip_readable", Success: passed, Message: "Check result."}},
	}
}

func multipartUpload(t *testing.T, artifact []byte) ([]byte, string) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("student", "Anna"); err != nil {
		t.Fatalf("write student field: %v", err)
	}
	if err := form.WriteField("assignment_id", "hw3"); err != nil {
		t.Fatalf("write assignment ID field: %v", err)
	}
	if artifact != nil {
		file, err := form.CreateFormFile("file", "work.zip")
		if err != nil {
			t.Fatalf("create file field: %v", err)
		}
		if _, err := file.Write(artifact); err != nil {
			t.Fatalf("write artifact: %v", err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatalf("close multipart form: %v", err)
	}
	return body.Bytes(), form.FormDataContentType()
}

func send(t *testing.T, handler http.Handler, method, path, contentType string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), method, path, body)
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func decode(t *testing.T, response *httptest.ResponseRecorder, status int, dest any) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("response = %d, %s, want status %d", response.Code, response.Body, status)
	}
	if err := json.Unmarshal(response.Body.Bytes(), dest); err != nil {
		t.Fatalf("decode response = %v, want nil error", err)
	}
}
