package analyze

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

const (
	// submissionIDKey identifies the submission ID in a request path.
	submissionIDKey = "submission_id"
	// contentTypeHeader gives the media type of an HTTP message.
	contentTypeHeader = "Content-Type"
	// maxRequestSize is the maximum size of a JSON request in bytes.
	maxRequestSize = 1024
)

var errInvalidRequest = errors.New("invalid analysis request")

// RegisterRoutes adds the internal Analyze routes to mux.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PUT /internal/reports/{submission_id}", s.putReport)
	mux.HandleFunc("GET /internal/reports/{submission_id}", s.getReport)
	mux.HandleFunc("GET /internal/assignments/{assignment_id}/reports", s.listReports)
}

func (s *Service) putReport(w http.ResponseWriter, r *http.Request) {
	submissionID := r.PathValue(submissionIDKey)
	if !api.ValidResourceID(submissionID) {
		writeError(w, http.StatusBadRequest, "invalid_request", "The submission ID has an incorrect format.")
		return
	}
	request, err := readAnalysisRequest(w, r)
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "The analysis request exceeds the size limit.")
		return
	}
	if err != nil || !api.ValidResourceID(request.ArtifactID) || !api.ValidAssignmentID(request.AssignmentID) {
		writeError(w, http.StatusBadRequest, "invalid_request", "Send a valid artifact_id and assignment_id in JSON.")
		return
	}
	report, err := s.analyze(r.Context(), submissionID, request)
	if err != nil {
		writeAnalysisError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Service) getReport(w http.ResponseWriter, r *http.Request) {
	submissionID := r.PathValue(submissionIDKey)
	if !api.ValidResourceID(submissionID) {
		writeError(w, http.StatusBadRequest, "invalid_request", "The submission ID has an incorrect format.")
		return
	}
	report, err := s.get(submissionID)
	if errors.Is(err, fs.ErrNotExist) {
		writeError(w, http.StatusNotFound, "report_not_found", "The submission has no build report.")
		return
	}
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Service) listReports(w http.ResponseWriter, r *http.Request) {
	assignmentID := r.PathValue("assignment_id")
	if !api.ValidAssignmentID(assignmentID) {
		writeError(w, http.StatusBadRequest, "invalid_request", "The assignment ID has an incorrect format.")
		return
	}
	reports, err := s.list(assignmentID)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, reports)
}

func readAnalysisRequest(w http.ResponseWriter, r *http.Request) (api.AnalyzeRequest, error) {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestSize))
	var request api.AnalyzeRequest
	if err := decoder.Decode(&request); err != nil {
		return api.AnalyzeRequest{}, err
	}
	err := decoder.Decode(new(any))
	if err == nil {
		return api.AnalyzeRequest{}, errInvalidRequest
	}
	if !errors.Is(err, io.EOF) {
		return api.AnalyzeRequest{}, err
	}
	return request, nil
}

func writeAnalysisError(w http.ResponseWriter, err error) {
	response := api.ErrorResponse{Service: "store"}
	var status int
	switch {
	case errors.Is(err, errStoreTimeout):
		status = http.StatusGatewayTimeout
		response.Code = "service_timeout"
		response.Message = "Store did not respond in time."
	case errors.Is(err, errStoreUnavailable):
		status = http.StatusServiceUnavailable
		response.Code = "service_unavailable"
		response.Message = "Store is unavailable."
	case errors.Is(err, errStoreResponse):
		status = http.StatusBadGateway
		response.Code = "upstream_error"
		response.Message = "Store sent an unexpected artifact response."
	default:
		writeStorageError(w, err)
		return
	}
	slog.Error("get artifact from Store", "error", err)
	writeJSON(w, status, response)
}

func writeStorageError(w http.ResponseWriter, err error) {
	slog.Error("access build report storage", "error", err)
	writeError(w, http.StatusInternalServerError, "storage_error", "Analyze could not complete the operation.")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, api.ErrorResponse{Code: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set(contentTypeHeader, "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Error("send JSON response", "error", err)
	}
}
