package analyze

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestCheckZIP(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		files      []string
		wantPassed []string
		wantFailed string
	}{
		{
			name:       "Go module in archive root",
			files:      []string{"go.mod", "cmd/main.go", "other/go.mod"},
			wantPassed: []string{"zip_readable", "go_module", "go_source"},
		},
		{
			name:       "Go module in the common folder",
			files:      []string{"project/", "project/go.mod", "project/cmd/main.go", "unused/"},
			wantPassed: []string{"zip_readable", "go_module", "go_source"},
		},
		{
			name:       "outside file prevents finding a common folder",
			files:      []string{"project/go.mod", "project/main.go", "README.md"},
			wantPassed: []string{"zip_readable"},
			wantFailed: "go_module",
		},
		{
			name:       "readme only",
			files:      []string{"README.md"},
			wantPassed: []string{"zip_readable"},
			wantFailed: "go_module",
		},
		{
			name:       "only test files and a differently cased extension",
			files:      []string{"go.mod", "main_test.go", "main.GO", "folder.go/"},
			wantPassed: []string{"zip_readable", "go_module"},
			wantFailed: "go_source",
		},
		{
			name:       "module name with different case",
			files:      []string{"Go.mod", "main.go"},
			wantPassed: []string{"zip_readable"},
			wantFailed: "go_module",
		},
		{
			name:       "corrupt archive",
			wantFailed: "zip_readable",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data := []byte("not a ZIP")
			if tc.files != nil {
				data = buildZIP(t, tc.files...)
			}

			checks := checkZIP(bytes.NewReader(data), int64(len(data)))

			wantCount := len(tc.wantPassed)
			if tc.wantFailed != "" {
				wantCount++
			}
			if len(checks) != wantCount {
				t.Fatalf("checkZIP(%v) = %+v, want %d checks", tc.files, checks, wantCount)
			}
			for i, id := range tc.wantPassed {
				if checks[i].ID != id || !checks[i].Success {
					t.Errorf("checkZIP(%v)[%d] = %+v, want successful %s", tc.files, i, checks[i], id)
				}
			}
			if tc.wantFailed != "" {
				failed := checks[wantCount-1]
				if failed.ID != tc.wantFailed || failed.Success || failed.Message == "" {
					t.Errorf("checkZIP(%v) last result = %+v, want failed %s with a message", tc.files, failed, tc.wantFailed)
				}
			}
		})
	}
}

func TestCheckZIPRejectsInvalidPaths(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"/abs.go", `folder\file.go`, "c:/abs.go", "C:relative.go", "a//b.go", "a/./b.go", "a/../b.go", "a//"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			data := buildZIP(t, "go.mod", "main.go", name)

			checks := checkZIP(bytes.NewReader(data), int64(len(data)))

			if len(checks) != 1 || checks[0].ID != "zip_readable" || checks[0].Success || checks[0].Message == "" {
				t.Errorf("checkZIP with path %q = %+v, want one failed zip_readable check with a message", name, checks)
			}
		})
	}
}

func buildZIP(t *testing.T, names ...string) []byte {
	t.Helper()
	var data bytes.Buffer
	writer := zip.NewWriter(&data)
	for _, name := range names {
		if _, err := writer.Create(name); err != nil {
			t.Fatalf("zip.Create(%q) = %v, want nil error", name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("zip.Close() = %v, want nil error", err)
	}
	return data.Bytes()
}
