package store

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

const (
	// idSize is the number of random bytes in each ID.
	idSize = 16
	// metadataName is the name of the file that contains the submission metadata.
	metadataName = "submission.json"
	// artifactName is the name of the file that contains the artifact.
	artifactName = "artifact"
	// stagingPrefix identifies directories with submissions that Store did not publish.
	stagingPrefix = ".submission-"
	// directoryMode gives only the owner access to a directory.
	directoryMode = 0o700
	// fileMode gives only the owner access to a file.
	fileMode = 0o600
)

var errArtifactNotFound = errors.New("artifact not found")

// Store saves and reads submissions in a local directory.
type Store struct {
	dir string
}

// New opens a store and creates the data directory if necessary.
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, directoryMode); err != nil {
		return nil, fmt.Errorf("create store directory: %w", err)
	}
	return &Store{dir: dir}, nil
}

func (s *Store) save(student, assignmentID string, artifact io.Reader) (api.Submission, error) {
	staging, err := os.MkdirTemp(s.dir, stagingPrefix)
	if err != nil {
		return api.Submission{}, fmt.Errorf("create temporary submission directory: %w", err)
	}
	defer removeStagingDirectory(staging)

	if err := writeArtifact(filepath.Join(staging, artifactName), artifact); err != nil {
		return api.Submission{}, err
	}
	entry := api.Submission{
		SubmissionID: newID(),
		Student:      student,
		AssignmentID: assignmentID,
		SubmittedAt:  time.Now().UTC(),
		ArtifactID:   newID(),
	}
	if err := writeMetadata(staging, entry); err != nil {
		return api.Submission{}, err
	}
	if err := os.Rename(staging, filepath.Join(s.dir, entry.SubmissionID)); err != nil {
		return api.Submission{}, fmt.Errorf("publish submission: %w", err)
	}
	return entry, nil
}

func (s *Store) get(id string) (api.Submission, error) {
	path := filepath.Join(id, metadataName)
	file, err := os.OpenInRoot(s.dir, path)
	if err != nil {
		return api.Submission{}, fmt.Errorf("open submission metadata: %w", err)
	}
	defer closeReadFile(file)

	var entry api.Submission
	if err := json.NewDecoder(file).Decode(&entry); err != nil {
		return api.Submission{}, fmt.Errorf("decode submission metadata: %w", err)
	}
	return entry, nil
}

func (s *Store) openArtifact(submissionID, artifactID string) (*os.File, error) {
	entry, err := s.get(submissionID)
	if err != nil {
		return nil, err
	}
	if entry.ArtifactID != artifactID {
		return nil, errArtifactNotFound
	}
	file, err := os.OpenInRoot(s.dir, filepath.Join(submissionID, artifactName))
	if err != nil {
		return nil, fmt.Errorf("open artifact: %w", err)
	}
	return file, nil
}

func (s *Store) list(assignmentID string) ([]api.Submission, error) {
	dirs, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("read store directory: %w", err)
	}
	entries := make([]api.Submission, 0)
	for _, dir := range dirs {
		if !dir.IsDir() || !api.ValidResourceID(dir.Name()) {
			continue
		}
		entry, err := s.get(dir.Name())
		if err != nil {
			return nil, err
		}
		if entry.AssignmentID == assignmentID {
			entries = append(entries, entry)
		}
	}
	slices.SortFunc(entries, func(a, b api.Submission) int {
		return cmp.Or(b.SubmittedAt.Compare(a.SubmittedAt), strings.Compare(a.SubmissionID, b.SubmissionID))
	})
	return entries, nil
}

func newID() string {
	var random [idSize]byte
	rand.Read(random[:])
	return hex.EncodeToString(random[:])
}

func writeArtifact(path string, artifact io.Reader) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if err != nil {
		return fmt.Errorf("create artifact: %w", err)
	}
	_, writeErr := io.Copy(file, artifact)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("write artifact: %w", err)
	}
	return nil
}

func writeMetadata(dir string, entry api.Submission) error {
	data, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("encode submission metadata: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, metadataName), data, fileMode); err != nil {
		return fmt.Errorf("write submission metadata: %w", err)
	}
	return nil
}

func removeStagingDirectory(dir string) {
	if err := os.RemoveAll(dir); err != nil {
		slog.Error("remove temporary submission directory", "error", err)
	}
}

func closeReadFile(file io.Closer) {
	if err := file.Close(); err != nil {
		slog.Error("close input file", "error", err)
	}
}
