package gateway_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

func TestGatewayRendersReportView(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		passed bool
		badge  string
	}{
		{
			name:   "passed",
			passed: true,
			badge:  `class="status status--passed">Проверка пройдена`,
		},
		{
			name:  "failed",
			badge: `class="status status--failed">Проверка не пройдена`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			entry := submission(submissionID)
			entry.Student = "Анна <em>Смирнова</em>"
			report := buildReport(submissionID, tc.passed)
			report.Checks[0].Message = "Archive & project details."
			mux := gatewayWithResponses(t,
				exchange{
					request:  "GET analyze.test" + analysisPath,
					status:   http.StatusOK,
					response: report,
				},
				exchange{
					request:  "GET store.test/internal/submissions/" + submissionID,
					status:   http.StatusOK,
					response: entry,
				},
			)

			response := send(t, mux, http.MethodGet, reportPath+"/view", "", nil)

			if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "text/html; charset=utf-8" {
				t.Fatalf("GET report view = %d, %q, want 200 and UTF-8 HTML", response.Code, response.Header().Get("Content-Type"))
			}
			body := response.Body.String()
			for _, fragment := range []string{
				tc.badge, "Анна &lt;em&gt;Смирнова&lt;/em&gt;", "Archive &amp; project details.",
				`datetime="2026-12-11T12:00:01Z"`, "zip_readable", "hw3", `href="` + reportPath + `"`,
			} {
				if !strings.Contains(body, fragment) {
					t.Errorf("GET report view is missing %q", fragment)
				}
			}
		})
	}
}

func TestGatewayReportViewReturnsJSONErrors(t *testing.T) {
	t.Parallel()

	t.Run("report missing", func(t *testing.T) {
		t.Parallel()
		mux := gatewayWithResponses(t, exchange{
			request:  "GET analyze.test" + analysisPath,
			status:   http.StatusNotFound,
			response: api.ErrorResponse{Code: "report_not_found", Message: "No report."},
		})

		response := send(t, mux, http.MethodGet, reportPath+"/view", "", nil)

		var problem api.ErrorResponse
		decode(t, response, http.StatusNotFound, &problem)
		if problem.Code != "report_not_found" {
			t.Errorf("GET report view error = %+v, want report_not_found", problem)
		}
	})
	t.Run("Store timeout", func(t *testing.T) {
		t.Parallel()
		mux := gatewayWithResponses(t,
			exchange{
				request:  "GET analyze.test" + analysisPath,
				status:   http.StatusOK,
				response: buildReport(submissionID, true),
			},
			exchange{
				request: "GET store.test/internal/submissions/" + submissionID,
				err:     context.DeadlineExceeded,
			},
		)

		response := send(t, mux, http.MethodGet, reportPath+"/view", "", nil)

		var problem api.ErrorResponse
		decode(t, response, http.StatusGatewayTimeout, &problem)
		if problem.Code != "service_timeout" || problem.Service != "store" {
			t.Errorf("GET report view error = %+v, want service_timeout for Store", problem)
		}
	})
}
