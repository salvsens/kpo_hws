package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

const (
	// storeSubmissionsPath is the internal path for Store submissions.
	storeSubmissionsPath = "/internal/submissions"
	// analyzeReportsPath is the internal path for Analyze reports.
	analyzeReportsPath = "/internal/reports"
	// assignmentsPath is the internal path prefix for assignment resources.
	assignmentsPath = "/internal/assignments/"
	// submissionNotFound is the error code for a missing submission.
	submissionNotFound = "submission_not_found"
	// reportNotFound is the error code for a missing report.
	reportNotFound = "report_not_found"
)

// Gateway connects public requests to Store and Analyze.
type Gateway struct {
	store   upstream
	analyze upstream
}

// New connects Gateway to the configured Store and Analyze URLs.
func New(storeURL, analyzeURL string, transport http.RoundTripper) (*Gateway, error) {
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	store, err := newUpstream(storeService, storeURL, storeTimeout, client)
	if err != nil {
		return nil, err
	}
	analyze, err := newUpstream(analyzeService, analyzeURL, analyzeTimeout, client)
	if err != nil {
		return nil, err
	}
	return &Gateway{store: store, analyze: analyze}, nil
}

func (g *Gateway) storeSubmission(ctx context.Context, data []byte, contentType, student, assignmentID string) (api.Submission, error) {
	var submission api.Submission
	err := g.store.do(ctx, upstreamRequest{
		method:      http.MethodPost,
		path:        storeSubmissionsPath,
		body:        bytes.NewReader(data),
		contentType: contentType,
		status:      http.StatusCreated,
	}, &submission)
	if err != nil {
		return api.Submission{}, err
	}
	if !validSubmission(submission) || submission.Student != student || submission.AssignmentID != assignmentID {
		return api.Submission{}, g.store.badResponse(errInvalidResponse)
	}
	return submission, nil
}

func (g *Gateway) getSubmission(ctx context.Context, submissionID string) (api.Submission, error) {
	var submission api.Submission
	err := g.store.get(ctx, storeSubmissionsPath+"/"+submissionID, submissionNotFound, &submission)
	if err != nil {
		return api.Submission{}, err
	}
	if !validSubmission(submission) || submission.SubmissionID != submissionID {
		return api.Submission{}, g.store.badResponse(errInvalidResponse)
	}
	return submission, nil
}

func (g *Gateway) analyzeSubmission(ctx context.Context, submission api.Submission) (api.BuildReport, error) {
	request, err := json.Marshal(api.AnalyzeRequest{
		ArtifactID:   submission.ArtifactID,
		AssignmentID: submission.AssignmentID,
	})
	if err != nil {
		return api.BuildReport{}, fmt.Errorf("encode analysis request: %w", err)
	}
	var report api.BuildReport
	err = g.analyze.do(ctx, upstreamRequest{
		method:      http.MethodPut,
		path:        analyzeReportsPath + "/" + submission.SubmissionID,
		body:        bytes.NewReader(request),
		contentType: jsonMediaType,
		status:      http.StatusOK,
	}, &report)
	if err != nil {
		return api.BuildReport{}, err
	}
	if !validReport(report) || report.SubmissionID != submission.SubmissionID || report.AssignmentID != submission.AssignmentID {
		return api.BuildReport{}, g.analyze.badResponse(errInvalidResponse)
	}
	return report, nil
}

func (g *Gateway) getReport(ctx context.Context, submissionID string) (api.BuildReport, error) {
	var report api.BuildReport
	err := g.analyze.get(ctx, analyzeReportsPath+"/"+submissionID, reportNotFound, &report)
	if err != nil {
		return api.BuildReport{}, err
	}
	if !validReport(report) || report.SubmissionID != submissionID {
		return api.BuildReport{}, g.analyze.badResponse(errInvalidResponse)
	}
	return report, nil
}

func validSubmission(submission api.Submission) bool {
	return api.ValidResourceID(submission.SubmissionID) && api.ValidResourceID(submission.ArtifactID) &&
		api.ValidAssignmentID(submission.AssignmentID) && submission.Student != "" && !submission.SubmittedAt.IsZero()
}

func validReport(report api.BuildReport) bool {
	if !api.ValidResourceID(report.SubmissionID) || !api.ValidAssignmentID(report.AssignmentID) ||
		report.CheckedAt.IsZero() || len(report.Checks) == 0 {
		return false
	}
	if slices.ContainsFunc(report.Checks, func(check api.CheckResult) bool { return check.ID == "" || check.Message == "" }) {
		return false
	}
	passed := !slices.ContainsFunc(report.Checks, func(check api.CheckResult) bool { return !check.Success })
	if report.Success != passed {
		return false
	}
	return (passed && report.Status == api.ReportPassed) || (!passed && report.Status == api.ReportFailed)
}
