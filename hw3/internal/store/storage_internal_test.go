package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

func TestFailedWriteIsNotPublished(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	stor, err := New(dir)
	if err != nil {
		t.Fatalf("New(%q) = %v, want nil error", dir, err)
	}
	previous, err := stor.save("Anna", "hw3", strings.NewReader("complete"))
	if err != nil {
		t.Fatalf("save complete submission = %v, want nil error", err)
	}
	broken := errors.New("read failed")
	reader := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(broken))

	entry, err := stor.save("Anna", "hw3", reader)

	if !errors.Is(err, broken) || entry != (api.Submission{}) {
		t.Errorf("save with read failure = %+v, %v, want zero submission and %v", entry, err, broken)
	}
	entries, listErr := stor.list("hw3")
	if listErr != nil || len(entries) != 1 || entries[0] != previous {
		t.Errorf("list(hw3) after failure = %+v, %v, want only %+v", entries, listErr, previous)
	}
	dirs, readErr := os.ReadDir(dir)
	if readErr != nil || len(dirs) != 1 || dirs[0].Name() != previous.SubmissionID {
		t.Errorf("ReadDir after failure = %v, %v, want only %s", dirs, readErr, previous.SubmissionID)
	}
}

func TestStoreIgnoresUnpublishedDirectoryAfterRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	staging := filepath.Join(dir, stagingPrefix+"unfinished")
	if err := os.Mkdir(staging, directoryMode); err != nil {
		t.Fatalf("Mkdir(%q) = %v, want nil error", staging, err)
	}
	if err := writeMetadata(staging, api.Submission{AssignmentID: "hw3"}); err != nil {
		t.Fatalf("write metadata to temporary directory = %v, want nil error", err)
	}
	stor, err := New(dir)
	if err != nil {
		t.Fatalf("New(%q) = %v, want nil error", dir, err)
	}

	entries, err := stor.list("hw3")

	if err != nil || len(entries) != 0 {
		t.Errorf("list(hw3) = %+v, %v, want empty list", entries, err)
	}
}
