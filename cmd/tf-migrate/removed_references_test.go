package main

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloudflare/tf-migrate/internal/accesspolicyphase"
)

func writeRefTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		path := filepath.Join(dir, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	return dir
}

// refsFound returns "addr file:line" for each warning, sorted, with file
// relative to dir. Each warning's first line is "addr  (path:line)".
func refsFound(t *testing.T, dir string) []string {
	t.Helper()
	files, aliases, err := findTerraformFilesWithAliases(dir, true, nil)
	require.NoError(t, err)
	cfg := config{sourceVersion: "v4", targetVersion: "v5"}
	var got []string
	for _, d := range scanRemovedResourceReferences(newTestLogger(), files, aliases, phaseOneTypes(cfg), true) {
		first := strings.SplitN(d.Detail, "\n", 2)[0]
		addr, where, ok := strings.Cut(first, "  (")
		require.True(t, ok, first)
		where = strings.TrimSuffix(where, ")")
		rel, err := filepath.Rel(dir, where)
		require.NoError(t, err)
		got = append(got, addr+" "+filepath.ToSlash(rel))
		assert.Equal(t, filepath.Base(where[:strings.LastIndex(where, ":")]), d.Subject.Filename)
	}
	sort.Strings(got)
	return got
}

func TestScanRemovedResourceReferences(t *testing.T) {
	// zone-settings is a module whose zone_settings_override phase 1 has
	// commented out; other holds a declared one and unrelated references.
	dir := writeRefTree(t, map[string]string{
		"zone-settings/main.tf": `# tf-migrate: resource "cloudflare_zone_settings_override" "this" {
# tf-migrate: }

removed {
  from = cloudflare_zone_settings_override.this
  lifecycle {
    destroy = false
  }
}

moved {
  from = cloudflare_zone_settings_override.this
  to   = cloudflare_zone_settings_override.renamed
}

import {
  to = cloudflare_zone_settings_override.this
  id = var.zone_id
}

resource "cloudflare_record" "www" {
  zone_id    = var.zone_id
  name       = "www"
  content    = "192.0.2.1"
  type       = "A"
  depends_on = [cloudflare_zone_settings_override.this]

  dynamic "tag" {
    for_each = cloudflare_zone_settings_override.this[*].id
    content {
      value = tag.value
    }
  }
}
`,
		"zone-settings/outputs.tf": `# A comment naming cloudflare_zone_settings_override.this is not a reference.
output "count" {
  value = length(cloudflare_zone_settings_override.this)
}

output "id" {
  value = "zone ${cloudflare_zone_settings_override.this[0].id}"
}

output "literal" {
  value = "cloudflare_zone_settings_override.this"
}

output "other_type" {
  value = cloudflare_record.missing.id
}
`,
		// Declared here, so its references resolve.
		"other/main.tf": `resource "cloudflare_zone_settings_override" "this" {
  zone_id = var.zone_id
}

output "id" {
  value = cloudflare_zone_settings_override.this.id
}
`,
		// Declared in other/, but a reference only resolves in its own module.
		"third/outputs.tf": `output "id" {
  value = cloudflare_zone_settings_override.this.id
}
`,
		// A file that doesn't parse might declare it: skip the directory.
		"broken/main.tf": `output "id" {
  value = cloudflare_zone_settings_override.this.id
}
`,
		"broken/bad.tf": `resource "x" {`,
	})

	assert.Equal(t, []string{
		"cloudflare_zone_settings_override.this third/outputs.tf:2",
		"cloudflare_zone_settings_override.this zone-settings/main.tf:17",
		"cloudflare_zone_settings_override.this zone-settings/main.tf:26",
		"cloudflare_zone_settings_override.this zone-settings/main.tf:29",
		"cloudflare_zone_settings_override.this zone-settings/outputs.tf:3",
		"cloudflare_zone_settings_override.this zone-settings/outputs.tf:7",
	}, refsFound(t, dir))
}

const removedRefsFixture = `terraform {
  required_providers {
    cloudflare = {
      source  = "cloudflare/cloudflare"
      version = "~> 4"
    }
  }
}

resource "cloudflare_zone_settings_override" "this" {
  zone_id = var.zone_id
  settings {
    brotli = "on"
  }
}

output "settings" {
  value = cloudflare_zone_settings_override.this.id
}

variable "zone_id" {
  type = string
}
`

// Both phases warn about the dangling reference: phase 1 because the v4
// plan fails once the resource is commented out, phase 2 because the
// reference is still there.
func TestRemovedResourceReferencesBothPhases(t *testing.T) {
	dir := writeRefTree(t, map[string]string{"main.tf": removedRefsFixture})
	cfg := config{configDir: dir, sourceVersion: "v4", targetVersion: "v5", targetProviderVersion: "5.30.0", skipVersionCheck: true}

	out := runWithAnswers(t, cfg)
	assert.Contains(t, out, "Phase 1 complete")
	assert.Contains(t, out, "Action required: remove references to resources phase 1 comments out")
	// The line is the reference's line in the file phase 1 wrote.
	b, err := os.ReadFile(filepath.Join(dir, "main.tf"))
	require.NoError(t, err)
	line := 0
	for i, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, "value = cloudflare_zone_settings_override.this.id") {
			line = i + 1
		}
	}
	require.NotZero(t, line)
	assert.Contains(t, out, "cloudflare_zone_settings_override.this  ("+filepath.Join(dir, "main.tf")+":"+strconv.Itoa(line)+")")
	assert.Contains(t, out, "1. Remove the references listed above, or the plan fails.")

	out = runWithAnswers(t, cfg)
	assert.Contains(t, out, "Phase 2")
	assert.Contains(t, out, "Action required: update references to resources the migration removed")
	assert.Contains(t, out, "cloudflare_zone_setting.<name>_<setting_id>")

	// Once the reference points at a generated resource, nothing is reported.
	main := filepath.Join(dir, "main.tf")
	b, err = os.ReadFile(main)
	require.NoError(t, err)
	fixed := strings.Replace(string(b), "cloudflare_zone_settings_override.this.id", "cloudflare_zone_setting.this_brotli.id", 1)
	require.NoError(t, os.WriteFile(main, []byte(fixed), 0o644))
	files, aliases, err := findTerraformFilesWithAliases(dir, false, nil)
	require.NoError(t, err)
	assert.Empty(t, scanRemovedResourceReferences(newTestLogger(), files, aliases, phaseOneTypes(cfg), false))
}

// Without references, phase 1 output is unchanged.
func TestRemovedResourceReferencesNone(t *testing.T) {
	fixture := strings.Replace(removedRefsFixture, "cloudflare_zone_settings_override.this.id", "var.zone_id", 1)
	dir := writeRefTree(t, map[string]string{"main.tf": fixture})
	cfg := config{configDir: dir, sourceVersion: "v4", targetVersion: "v5", targetProviderVersion: "5.30.0", skipVersionCheck: true}

	out := runWithAnswers(t, cfg)
	assert.Contains(t, out, "Phase 1 complete")
	assert.NotContains(t, out, "Action required: remove references")
	assert.Contains(t, out, "  1. Commit and push the modified .tf and .tofu files.")
}

// With --quiet, phase 1 still lists the references its next steps refer to.
func TestRemovedResourceReferencesQuiet(t *testing.T) {
	dir := writeRefTree(t, map[string]string{"main.tf": removedRefsFixture})
	cfg := config{configDir: dir, quiet: true, sourceVersion: "v4", targetVersion: "v5", targetProviderVersion: "5.30.0", skipVersionCheck: true}

	out := runWithAnswers(t, cfg)
	assert.Contains(t, out, "Action required: remove references to resources phase 1 comments out")
	assert.Contains(t, out, "cloudflare_zone_settings_override.this  (")
	assert.Contains(t, out, "1. Remove the references listed above, or the plan fails.")
}

// A file symlinked into a module declares its resources there too, and a
// reference in it resolves in any module that links it.
func TestScanRemovedResourceReferencesSymlinks(t *testing.T) {
	dir := writeRefTree(t, map[string]string{
		"modules/common.tf": `resource "cloudflare_zone_settings_override" "shared" {
  zone_id = var.zone_id
}

output "local_id" {
  value = cloudflare_zone_settings_override.local.id
}
`,
		"modules/a/main.tf": `resource "cloudflare_zone_settings_override" "local" {
  zone_id = var.zone_id
}

output "shared_id" {
  value = cloudflare_zone_settings_override.shared.id
}

output "missing_id" {
  value = cloudflare_zone_settings_override.missing.id
}
`,
	})
	require.NoError(t, os.Symlink("../common.tf", filepath.Join(dir, "modules", "a", "common.tf")))

	assert.Equal(t, []string{
		"cloudflare_zone_settings_override.missing modules/a/main.tf:10",
	}, refsFound(t, dir))
}

// In Access policy step 2, phase 1 comments the policies out while
// tf-migrate's own record file still refers to them. That file is rewritten in
// the same run, so its references aren't reported.
func TestRemovedResourceReferencesSkipAccessPolicyRecord(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.tf"), []byte(phasedFixture), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "providers.tf"), []byte("provider \"cloudflare\" {}\n"), 0o600))
	cfg := config{configDir: dir, sourceVersion: "v4", targetVersion: "v5", targetProviderVersion: "5.29.0", skipVersionCheck: true}

	runWithAnswers(t, cfg) // step 1: record
	checkAll(t, dir)
	out := runWithAnswers(t, cfg) // step 2: phase 1 for the policies
	assert.Contains(t, out, "make-access-policies-reusable --ids")
	assert.NotContains(t, out, accesspolicyphase.RecordFile+":")
	assert.NotContains(t, out, "remove references to resources phase 1 comments out")
}

// With --skip-phase-check after step 1, the record isn't frozen and still
// refers to the policies the full migration replaces with removed blocks, so
// the full migration reports those references.
func TestRemovedResourceReferencesRecordAfterSkipPhaseCheck(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.tf"), []byte(phasedFixture), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "providers.tf"), []byte("provider \"cloudflare\" {}\n"), 0o600))
	cfg := config{configDir: dir, sourceVersion: "v4", targetVersion: "v5", targetProviderVersion: "5.29.0", skipVersionCheck: true}

	runWithAnswers(t, cfg) // step 1: record
	cfg.skipPhaseCheck = true
	out := runWithAnswers(t, cfg)
	assert.Contains(t, out, "Action required: update references to resources the migration removed")
	assert.Contains(t, out, "cloudflare_access_policy.allow  ("+filepath.Join(dir, accesspolicyphase.RecordFile)+":")
}
