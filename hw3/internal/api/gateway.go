package api

// ReportMissing is the status of a submission without a saved build report.
const ReportMissing = "report_missing"

// SubmissionResult contains a submission, its build report, and its report view URL.
type SubmissionResult struct {
	Submission Submission  `json:"submission"`
	Report     BuildReport `json:"report"`
	ViewURL    string      `json:"view_url"`
}

// AssignmentReports contains the report summary and submissions for an assignment.
type AssignmentReports struct {
	AssignmentID string             `json:"assignment_id"`
	Counts       ReportCounts       `json:"counts"`
	Submissions  []SubmissionReport `json:"submissions"`
}

// ReportCounts contains the number of submissions in each report status.
type ReportCounts struct {
	Total         int `json:"total"`
	Passed        int `json:"passed"`
	Failed        int `json:"failed"`
	ReportMissing int `json:"report_missing"`
}

// SubmissionReport contains the status and report URL for one submission.
type SubmissionReport struct {
	Submission Submission `json:"submission"`
	Status     string     `json:"status"`
	Success    *bool      `json:"success"`
	ReportURL  *string    `json:"report_url"`
}
