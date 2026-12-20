package gateway

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

func (g *Gateway) getSummary(ctx context.Context, assignmentID string) (api.AssignmentReports, error) {
	submissions, err := g.listSubmissions(ctx, assignmentID)
	if err != nil {
		return api.AssignmentReports{}, err
	}
	reports, err := g.listReports(ctx, assignmentID)
	if err != nil {
		return api.AssignmentReports{}, err
	}
	slices.SortFunc(submissions, func(a, b api.Submission) int {
		return cmp.Or(b.SubmittedAt.Compare(a.SubmittedAt), strings.Compare(a.SubmissionID, b.SubmissionID))
	})
	return summarize(assignmentID, submissions, reports), nil
}

func (g *Gateway) listSubmissions(ctx context.Context, assignmentID string) ([]api.Submission, error) {
	var submissions []api.Submission
	err := g.store.get(ctx, assignmentsPath+assignmentID+"/submissions", "", &submissions)
	if err != nil {
		return nil, err
	}
	if submissions == nil {
		return nil, g.store.badResponse(errInvalidResponse)
	}
	seen := make(map[string]bool, len(submissions))
	for _, entry := range submissions {
		if !validSubmission(entry) || entry.AssignmentID != assignmentID || seen[entry.SubmissionID] {
			return nil, g.store.badResponse(errInvalidResponse)
		}
		seen[entry.SubmissionID] = true
	}
	return submissions, nil
}

func (g *Gateway) listReports(ctx context.Context, assignmentID string) (map[string]api.BuildReport, error) {
	var reports []api.BuildReport
	err := g.analyze.get(ctx, assignmentsPath+assignmentID+"/reports", "", &reports)
	if err != nil {
		return nil, err
	}
	if reports == nil {
		return nil, g.analyze.badResponse(errInvalidResponse)
	}
	byID := make(map[string]api.BuildReport, len(reports))
	for _, report := range reports {
		if !validReport(report) || report.AssignmentID != assignmentID {
			return nil, g.analyze.badResponse(errInvalidResponse)
		}
		if _, exists := byID[report.SubmissionID]; exists {
			return nil, g.analyze.badResponse(errInvalidResponse)
		}
		byID[report.SubmissionID] = report
	}
	return byID, nil
}

func summarize(assignmentID string, submissions []api.Submission, reports map[string]api.BuildReport) api.AssignmentReports {
	result := api.AssignmentReports{
		AssignmentID: assignmentID,
		Counts:       api.ReportCounts{Total: len(submissions)},
		Submissions:  make([]api.SubmissionReport, 0, len(submissions)),
	}
	for _, submission := range submissions {
		entry := api.SubmissionReport{Submission: submission, Status: api.ReportMissing}
		report, exists := reports[submission.SubmissionID]
		switch {
		case !exists:
			result.Counts.ReportMissing++
		case report.Success:
			result.Counts.Passed++
		default:
			result.Counts.Failed++
		}
		if exists {
			entry.Status = report.Status
			entry.Success = new(report.Success)
			entry.ReportURL = new(reportURL(submission.SubmissionID))
		}
		result.Submissions = append(result.Submissions, entry)
	}
	return result
}
