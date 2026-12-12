package gateway

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
	"github.com/salvsens/kpo_hws/hw3/internal/httpserver"
)

const (
	// submissionIDKey identifies the submission ID in a request path.
	submissionIDKey = "submission_id"
	// invalidRequestCode identifies an invalid client request.
	invalidRequestCode = "invalid_request"
	// invalidSubmissionIDMessage tells the client that the submission ID has an incorrect format.
	invalidSubmissionIDMessage = "The submission ID has an incorrect format."
)

// RegisterRoutes adds the public Gateway routes to mux.
func (g *Gateway) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /submissions", g.postSubmission)
	mux.HandleFunc("POST /submissions/{submission_id}/analyze", g.retryAnalysis)
	mux.HandleFunc("GET /submissions/{submission_id}/report", g.readReport)
	mux.HandleFunc("GET /submissions/{submission_id}/report/view", g.readReportView)
	mux.HandleFunc("GET /assignments/{assignment_id}/reports", g.readSummary)
}

func (g *Gateway) postSubmission(w http.ResponseWriter, r *http.Request) {
	var data bytes.Buffer
	upload, err := httpserver.ReadUpload(w, r, &data)
	if err != nil {
		writeUploadError(w, err)
		return
	}
	upload.Close()

	submission, err := g.storeSubmission(r.Context(), data.Bytes(), r.Header.Get(contentTypeHeader), upload.Student, upload.AssignmentID)
	if err != nil {
		writeFailure(w, err, api.ErrorResponse{
			Message: "Store did not confirm the save. Check the assignment summary before uploading again.",
		})
		return
	}
	g.sendAnalysis(w, r, submission, http.StatusCreated)
}

func (g *Gateway) retryAnalysis(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(submissionIDKey)
	if !api.ValidResourceID(id) {
		writeError(w, http.StatusBadRequest, invalidRequestCode, invalidSubmissionIDMessage)
		return
	}
	submission, err := g.getSubmission(r.Context(), id)
	if err != nil {
		writeFailure(w, err, api.ErrorResponse{})
		return
	}
	g.sendAnalysis(w, r, submission, http.StatusOK)
}

func (g *Gateway) sendAnalysis(w http.ResponseWriter, r *http.Request, submission api.Submission, status int) {
	report, err := g.analyzeSubmission(r.Context(), submission)
	if err != nil {
		writeFailure(w, err, api.ErrorResponse{
			SubmissionID: submission.SubmissionID,
			Message:      "The submission is saved. Check the report or retry the analysis by ID.",
		})
		return
	}
	httpserver.WriteJSON(w, status, api.SubmissionResult{
		Submission: submission,
		Report:     report,
		ViewURL:    reportURL(submission.SubmissionID) + "/view",
	})
}

func (g *Gateway) readReport(w http.ResponseWriter, r *http.Request) {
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
	httpserver.WriteJSON(w, http.StatusOK, report)
}

func (g *Gateway) readSummary(w http.ResponseWriter, r *http.Request) {
	assignmentID := r.PathValue("assignment_id")
	if !api.ValidAssignmentID(assignmentID) {
		writeError(w, http.StatusBadRequest, invalidRequestCode, "The assignment ID has an incorrect format.")
		return
	}
	summary, err := g.getSummary(r.Context(), assignmentID)
	if err != nil {
		writeFailure(w, err, api.ErrorResponse{})
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, summary)
}

func writeUploadError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, httpserver.ErrUploadTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "The file or request exceeds the upload limit.")
	case errors.Is(err, httpserver.ErrInvalidUpload):
		writeError(w, http.StatusBadRequest, invalidRequestCode, "Send a valid student, assignment_id, and one file in multipart/form-data.")
	default:
		writeFailure(w, err, api.ErrorResponse{})
	}
}

func writeFailure(w http.ResponseWriter, err error, response api.ErrorResponse) {
	status := http.StatusInternalServerError
	response.Code = "gateway_error"
	message := "Gateway could not complete the request."
	if failure, ok := errors.AsType[*dependencyError](err); ok {
		status = failure.status
		response.Code = failure.code
		if status != http.StatusNotFound {
			response.Service = failure.service
		}
		message = failureMessage(failure)
	}
	if status >= http.StatusInternalServerError {
		slog.Error("complete Gateway request", "error", err)
	}
	if response.Message == "" {
		response.Message = message
	}
	httpserver.WriteJSON(w, status, response)
}

func failureMessage(failure *dependencyError) string {
	switch {
	case failure.code == submissionNotFound:
		return "The submission does not exist."
	case failure.code == reportNotFound:
		return "The submission has no build report."
	case failure.status == http.StatusServiceUnavailable:
		return "Service " + failure.service + " is unavailable."
	case failure.status == http.StatusGatewayTimeout:
		return "Service " + failure.service + " did not respond in time."
	default:
		return "Service " + failure.service + " sent an unexpected response."
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpserver.WriteJSON(w, status, api.ErrorResponse{Code: code, Message: message})
}

func reportURL(submissionID string) string {
	return "/submissions/" + submissionID + "/report"
}
