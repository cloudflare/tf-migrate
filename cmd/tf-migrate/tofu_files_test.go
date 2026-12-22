package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestListTerraformFilesIncludesTofu(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"main.tf":                  "",
		"main.tofu":                "",
		"versions.tofu":            "",
		"main.tofu.backup":         "",
		"override.tofu.json":       "",
		"terraform.tfvars":         "",
		"modules/a/resources.tofu": "",
	})

	got, err := listTerraformFiles(dir, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	var rel []string
	for _, p := range got {
		r, _ := filepath.Rel(dir, p)
		rel = append(rel, filepath.ToSlash(r))
	}
	want := "main.tf main.tofu modules/a/resources.tofu versions.tofu"
	if strings.Join(rel, " ") != want {
		t.Errorf("want %q, got %q", want, strings.Join(rel, " "))
	}
}

// A project whose resources and required_providers live in .tofu files gets
// the resources migrated and the provider version bumped. When main.tf and
// main.tofu both exist (OpenTofu loads only main.tofu, Terraform only
// main.tf), both are migrated.
func TestMigrateTofuFiles(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"versions.tofu": symlinkTestProviders,
		"main.tofu":     symlinkTestRecord,
		"main.tf":       symlinkTestRecord,
	})
	runSymlinkMigration(t, config{configDir: dir, outputDir: dir, backup: true})

	for _, f := range []string{"main.tofu", "main.tf"} {
		got := readFile(t, filepath.Join(dir, f))
		if strings.Count(got, `resource "cloudflare_dns_record" "www"`) != 1 || strings.Contains(got, "cloudflare_record\" ") {
			t.Errorf("%s not migrated:\n%s", f, got)
		}
		if n := strings.Count(got, "moved {"); n != 1 {
			t.Errorf("%s: want 1 moved block, got %d:\n%s", f, n, got)
		}
		if readFile(t, filepath.Join(dir, f+".backup")) != symlinkTestRecord {
			t.Errorf("%s.backup does not hold the original", f)
		}
	}
	if got := readFile(t, filepath.Join(dir, "versions.tofu")); !strings.Contains(got, `version = "5.29.0"`) {
		t.Errorf("provider version not bumped in versions.tofu:\n%s", got)
	}
}
