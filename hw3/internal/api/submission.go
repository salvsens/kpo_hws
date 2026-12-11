package api

import (
	"regexp"
	"time"
)

const (
	// MaxArtifactSize is the maximum size of an uploaded file in bytes.
	MaxArtifactSize = 20 * 1024 * 1024

	// MaxUploadSize is the maximum size of a multipart request in bytes.
	MaxUploadSize = 21 * 1024 * 1024
)

var (
	assignmentIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	resourceIDPattern   = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// Submission contains the metadata of a saved submission.
type Submission struct {
	SubmissionID string    `json:"submission_id"`
	Student      string    `json:"student"`
	AssignmentID string    `json:"assignment_id"`
	SubmittedAt  time.Time `json:"submitted_at"`
	ArtifactID   string    `json:"artifact_id"`
}

// ErrorResponse contains the code and message of an HTTP error.
type ErrorResponse struct {
	Code         string `json:"code"`
	Message      string `json:"message"`
	Service      string `json:"service,omitempty"`
	SubmissionID string `json:"submission_id,omitempty"`
}

// ValidAssignmentID reports whether the ID has the correct assignment ID format.
func ValidAssignmentID(id string) bool {
	return assignmentIDPattern.MatchString(id)
}

// ValidResourceID reports whether the ID has the correct submission or artifact ID format.
func ValidResourceID(id string) bool {
	return resourceIDPattern.MatchString(id)
}
