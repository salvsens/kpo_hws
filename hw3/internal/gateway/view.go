package gateway

import (
	"bytes"
	_ "embed"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"time"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

//go:embed report.html
var reportHTML string

var reportTemplate = template.Must(template.New("report").Parse(reportHTML))

type reportView struct {
	Submission api.Submission
	Report     api.BuildReport
	ReportURL  string
	CheckedAt  string
	TimeLabel  string
}

func (g *Gateway) readReportView(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(submissionIDKey)
	if !api.ValidResourceID(id) {
		writeError(w, http.StatusBadRequest, invalidRequestCode, invalidSubmissionIDMessage)
		return
	}
	report, err := g.getReport(r.Context(), id)
	if err != nil {
		writeFailure(w, err, api.ErrorResponse{})
		return
	}
	submission, err := g.getSubmission(r.Context(), id)
	if failure, ok := errors.AsType[*dependencyError](err); ok && failure.status == http.StatusNotFound {
		err = g.store.badResponse(err)
	}
	if err != nil {
		writeFailure(w, err, api.ErrorResponse{})
		return
	}
	if submission.AssignmentID != report.AssignmentID {
		writeFailure(w, g.store.badResponse(errInvalidResponse), api.ErrorResponse{})
		return
	}
	writeReportView(w, submission, report)
}

func writeReportView(w http.ResponseWriter, submission api.Submission, report api.BuildReport) {
	checkedAt := report.CheckedAt.UTC()
	var page bytes.Buffer
	err := reportTemplate.Execute(&page, reportView{
		Submission: submission,
		Report:     report,
		ReportURL:  reportURL(submission.SubmissionID),
		CheckedAt:  checkedAt.Format(time.RFC3339Nano),
		TimeLabel:  checkedAt.Format("02.01.2006, 15:04:05") + " UTC",
	})
	if err != nil {
		writeFailure(w, err, api.ErrorResponse{})
		return
	}
	w.Header().Set(contentTypeHeader, "text/html; charset=utf-8")
	if _, err := page.WriteTo(w); err != nil {
		slog.Error("send report view", "error", err)
	}
}
