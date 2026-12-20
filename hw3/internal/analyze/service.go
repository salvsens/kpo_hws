package analyze

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

const (
	// directoryMode gives only the owner access to a directory.
	directoryMode = 0o700
)

var errInvalidStoreURL = errors.New("invalid Store URL")

// Service checks artifacts from Store and saves their build reports.
type Service struct {
	dir       string
	storeURL  *url.URL
	client    *http.Client
	publishMu sync.Mutex
}

// New creates the report directory if necessary and sets up the Store client.
func New(dir, storeURL string, transport http.RoundTripper) (*Service, error) {
	base, err := url.Parse(storeURL)
	if err != nil || base.Hostname() == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return nil, errInvalidStoreURL
	}
	if err := os.MkdirAll(dir, directoryMode); err != nil {
		return nil, fmt.Errorf("create report directory: %w", err)
	}
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &Service{dir: dir, storeURL: base, client: client}, nil
}

func (s *Service) analyze(ctx context.Context, submissionID string, request api.AnalyzeRequest) (api.BuildReport, error) {
	saved, err := s.get(submissionID)
	if !errors.Is(err, fs.ErrNotExist) {
		return saved, err
	}
	artifact, err := s.readArtifact(ctx, submissionID, request.ArtifactID)
	if err != nil {
		return api.BuildReport{}, err
	}
	checks := checkZIP(bytes.NewReader(artifact), int64(len(artifact)))
	passed := !slices.ContainsFunc(checks, func(check api.CheckResult) bool { return !check.Success })
	status := api.ReportPassed
	if !passed {
		status = api.ReportFailed
	}
	return s.publish(api.BuildReport{
		SubmissionID: submissionID,
		AssignmentID: request.AssignmentID,
		CheckedAt:    time.Now().UTC(),
		Status:       status,
		Success:      passed,
		Checks:       checks,
	})
}
