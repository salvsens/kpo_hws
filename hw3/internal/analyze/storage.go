package analyze

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

const (
	// reportExtension marks a published report.
	reportExtension = ".json"
	// stagingPrefix marks a report that is not yet published.
	stagingPrefix = ".report-"
)

func (s *Service) publish(report api.BuildReport) (api.BuildReport, error) {
	s.publishMu.Lock()
	defer s.publishMu.Unlock()

	saved, err := s.get(report.SubmissionID)
	if !errors.Is(err, fs.ErrNotExist) {
		return saved, err
	}
	file, err := os.CreateTemp(s.dir, stagingPrefix)
	if err != nil {
		return api.BuildReport{}, fmt.Errorf("create temporary build report: %w", err)
	}
	defer removeDraft(file.Name())

	writeErr := json.NewEncoder(file).Encode(report)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return api.BuildReport{}, fmt.Errorf("write build report: %w", err)
	}
	if err := os.Rename(file.Name(), filepath.Join(s.dir, report.SubmissionID+reportExtension)); err != nil {
		return api.BuildReport{}, fmt.Errorf("publish build report: %w", err)
	}
	return report, nil
}

func (s *Service) get(submissionID string) (api.BuildReport, error) {
	file, err := os.OpenInRoot(s.dir, submissionID+reportExtension)
	if err != nil {
		return api.BuildReport{}, fmt.Errorf("open build report: %w", err)
	}
	defer closeInput(file)

	var report api.BuildReport
	if err := json.NewDecoder(file).Decode(&report); err != nil {
		return api.BuildReport{}, fmt.Errorf("decode build report: %w", err)
	}
	return report, nil
}

func (s *Service) list(assignmentID string) ([]api.BuildReport, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("read report directory: %w", err)
	}
	reports := make([]api.BuildReport, 0)
	for _, entry := range entries {
		submissionID, found := strings.CutSuffix(entry.Name(), reportExtension)
		if !entry.Type().IsRegular() || !found || !api.ValidResourceID(submissionID) {
			continue
		}
		report, err := s.get(submissionID)
		if err != nil {
			return nil, err
		}
		if report.AssignmentID == assignmentID {
			reports = append(reports, report)
		}
	}
	return reports, nil
}

func removeDraft(path string) {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Error("remove temporary build report", "error", err)
	}
}
