package analyze

import (
	"archive/zip"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/salvsens/kpo_hws/hw3/internal/api"
)

const (
	// zipReadableCheck is the ID of the ZIP directory check.
	zipReadableCheck = "zip_readable"
	// goModuleCheck is the ID of the project root check.
	goModuleCheck = "go_module"
	// goSourceCheck is the ID of the Go source file check.
	goSourceCheck = "go_source"
	// moduleFileName is the name of the Go module file.
	moduleFileName = "go.mod"
)

func checkZIP(reader io.ReaderAt, size int64) []api.CheckResult {
	archive, err := zip.NewReader(reader, size)
	if errors.Is(err, zip.ErrInsecurePath) {
		return []api.CheckResult{{ID: zipReadableCheck, Message: "The ZIP directory contains an invalid path."}}
	}
	if err != nil {
		return []api.CheckResult{{ID: zipReadableCheck, Message: "The ZIP directory cannot be read."}}
	}
	files := make([]string, 0, len(archive.File))
	for _, entry := range archive.File {
		if !validZIPPath(entry.Name, entry.Mode().IsDir()) {
			return []api.CheckResult{{ID: zipReadableCheck, Message: "The ZIP directory contains an invalid path."}}
		}
		if entry.Mode().IsRegular() {
			files = append(files, entry.Name)
		}
	}

	checks := []api.CheckResult{{ID: zipReadableCheck, Success: true, Message: "The ZIP directory is valid."}}
	root, found := moduleRoot(files)
	if !found {
		return append(checks, api.CheckResult{ID: goModuleCheck, Message: "The archive has no go.mod in the project root."})
	}
	checks = append(checks, api.CheckResult{ID: goModuleCheck, Success: true, Message: "The project root contains go.mod."})
	if !hasGoSource(files, root) {
		return append(checks, api.CheckResult{ID: goSourceCheck, Message: "The project has no Go source file other than test files."})
	}
	return append(checks, api.CheckResult{ID: goSourceCheck, Success: true, Message: "The project contains a Go source file."})
}

func validZIPPath(name string, isDirectory bool) bool {
	if strings.ContainsAny(name, "\\\x00") || hasDrivePrefix(name) {
		return false
	}
	if isDirectory {
		name = strings.TrimSuffix(name, "/")
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func hasDrivePrefix(name string) bool {
	return len(name) >= 2 && name[1] == ':' &&
		((name[0] >= 'a' && name[0] <= 'z') || (name[0] >= 'A' && name[0] <= 'Z'))
}

func moduleRoot(files []string) (string, bool) {
	if slices.Contains(files, moduleFileName) {
		return "", true
	}
	if len(files) == 0 {
		return "", false
	}
	folder, _, found := strings.Cut(files[0], "/")
	if !found {
		return "", false
	}
	root := folder + "/"
	if slices.ContainsFunc(files, func(name string) bool { return !strings.HasPrefix(name, root) }) {
		return "", false
	}
	return root, slices.Contains(files, root+moduleFileName)
}

func hasGoSource(files []string, root string) bool {
	return slices.ContainsFunc(files, func(name string) bool {
		return strings.HasPrefix(name, root) && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
	})
}
