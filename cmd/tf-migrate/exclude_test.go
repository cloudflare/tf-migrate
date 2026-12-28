package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// newExcludeTree builds:
//
//	main.tf
//	states/prod/main.tf
//	states/zero-trust/main.tf
//	modules/zero-trust/main.tf
//	states/prod/modules/main.tf
func newExcludeTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, rel := range []string{
		"main.tf",
		"states/prod/main.tf",
		"states/zero-trust/main.tf",
		"modules/zero-trust/main.tf",
		"states/prod/modules/main.tf",
	} {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("# "+rel+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestListTerraformFilesExclude(t *testing.T) {
	all := []string{
		"main.tf",
		"modules/zero-trust/main.tf",
		"states/prod/main.tf",
		"states/prod/modules/main.tf",
		"states/zero-trust/main.tf",
	}
	tests := []struct {
		name    string
		exclude []string
		want    []string
	}{
		{"none", nil, all},
		// A name matches at any depth (the behaviour before paths were supported).
		{"name", []string{"zero-trust"}, []string{"main.tf", "states/prod/main.tf", "states/prod/modules/main.tf"}},
		{"name wildcard", []string{"zero-*"}, []string{"main.tf", "states/prod/main.tf", "states/prod/modules/main.tf"}},
		{"name at any depth", []string{"modules"}, []string{"main.tf", "states/prod/main.tf", "states/zero-trust/main.tf"}},
		{"name with trailing slash", []string{"modules/"}, []string{"main.tf", "states/prod/main.tf", "states/zero-trust/main.tf"}},
		// A path matches only that directory, relative to the config dir.
		{"./ makes it a path", []string{"./modules"}, []string{"main.tf", "states/prod/main.tf", "states/prod/modules/main.tf", "states/zero-trust/main.tf"}},
		{"path", []string{"states/zero-trust"}, []string{"main.tf", "modules/zero-trust/main.tf", "states/prod/main.tf", "states/prod/modules/main.tf"}},
		{"path with ./ and trailing slash", []string{"./states/zero-trust/"}, []string{"main.tf", "modules/zero-trust/main.tf", "states/prod/main.tf", "states/prod/modules/main.tf"}},
		{"path wildcard", []string{"states/*"}, []string{"main.tf", "modules/zero-trust/main.tf"}},
		{"parent path excludes subtree", []string{"states"}, []string{"main.tf", "modules/zero-trust/main.tf"}},
		{"nested path", []string{"states/prod/modules"}, []string{"main.tf", "modules/zero-trust/main.tf", "states/prod/main.tf", "states/zero-trust/main.tf"}},
		{"path that does not exist", []string{"other/zero-trust"}, all},
		{"several", []string{"modules", "states/prod"}, []string{"main.tf", "states/zero-trust/main.tf"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := newExcludeTree(t)
			files, err := listTerraformFiles(dir, true, tt.exclude)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range files {
				rel, err := filepath.Rel(dir, f)
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, filepath.ToSlash(rel))
			}
			sort.Strings(got)
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Errorf("exclude %v:\n got  %v\n want %v", tt.exclude, got, tt.want)
			}
		})
	}
}
