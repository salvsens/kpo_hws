package api

import "time"

const (
	// ReportPassed is the status of a report with all checks successful.
	ReportPassed = "passed"
	// ReportFailed is the status of a report with a failed check.
	ReportFailed = "failed"
)

// AnalyzeRequest identifies the artifact and its assignment.
type AnalyzeRequest struct {
	ArtifactID   string `json:"artifact_id"`
	AssignmentID string `json:"assignment_id"`
}

// CheckResult contains the result and message of one check.
type CheckResult struct {
	ID      string `json:"id"`
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// BuildReport contains the results of the checks for one submission.
type BuildReport struct {
	SubmissionID string        `json:"submission_id"`
	AssignmentID string        `json:"assignment_id"`
	CheckedAt    time.Time     `json:"checked_at"`
	Status       string        `json:"status"`
	Success      bool          `json:"success"`
	Checks       []CheckResult `json:"checks"`
}
