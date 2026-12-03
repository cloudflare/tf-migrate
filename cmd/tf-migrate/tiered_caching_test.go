package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloudflare/tf-migrate/internal/pipeline"
)

// migrateTree runs the config migration over dir in place and returns the
// diagnostics, which runFullMigration only prints.
func migrateTree(t *testing.T, dir string) hcl.Diagnostics {
	t.Helper()
	cfg := config{
		configDir:             dir,
		outputDir:             dir,
		recursive:             true,
		sourceVersion:         "v4",
		targetVersion:         "v5",
		targetProviderVersion: "5.29.0",
		skipVersionCheck:      true,
	}
	providers := getProviders(cfg.resourcesToMigrate...)
	_, diags, err := processConfigFiles(newTestLogger(), pipeline.BuildConfigPipeline(newTestLogger(), providers), cfg)
	require.NoError(t, err)
	return diags
}

func summaries(diags hcl.Diagnostics) string {
	var s []string
	for _, d := range diags {
		s = append(s, d.Summary)
	}
	return strings.Join(s, "\n")
}

func resourceCount(s, typ string) int {
	return strings.Count(s, `resource "`+typ+`"`)
}

// v4 cloudflare_argo.tiered_caching and cloudflare_tiered_cache both wrote
// /zones/{zone_id}/argo/tiered_caching. Migrated together they must produce one
// cloudflare_argo_tiered_caching per zone, the one from cloudflare_tiered_cache.
func TestDedupeTieredCaching(t *testing.T) {
	t.Run("argo with smart_routing and tiered_caching", func(t *testing.T) {
		dir := writeTree(t, map[string]string{"main.tf": `
resource "cloudflare_argo" "a" {
  zone_id        = var.zone_id
  smart_routing  = "on"
  tiered_caching = "on"
}

resource "cloudflare_tiered_cache" "t" {
  zone_id    = var.zone_id
  cache_type = "smart"
}
`})
		diags := migrateTree(t, dir)
		got := readFile(t, filepath.Join(dir, "main.tf"))

		assert.Equal(t, 1, resourceCount(got, "cloudflare_argo_tiered_caching"), got)
		assert.Contains(t, got, `resource "cloudflare_argo_tiered_caching" "t"`)
		assert.NotContains(t, got, "a_tiered")
		assert.Equal(t, 1, importCount(got), got)
		assert.Contains(t, got, "to = cloudflare_argo_tiered_caching.t")
		assert.Contains(t, got, `resource "cloudflare_argo_smart_routing" "a"`)
		assert.Contains(t, got, "to   = cloudflare_argo_smart_routing.a")

		s := summaries(diags)
		assert.Contains(t, s, "Merged duplicate tiered caching resource for cloudflare_argo.a")
		assert.NotContains(t, s, "import tiered caching resource for cloudflare_argo.a")
		assert.NotContains(t, s, "conflicting")
	})

	t.Run("argo with only tiered_caching moves to the kept resource", func(t *testing.T) {
		dir := writeTree(t, map[string]string{"main.tf": `
resource "cloudflare_argo" "a" {
  zone_id        = var.zone_id
  tiered_caching = "on"
}

resource "cloudflare_tiered_cache" "t" {
  zone_id    = var.zone_id
  cache_type = "generic"
}
`})
		migrateTree(t, dir)
		got := readFile(t, filepath.Join(dir, "main.tf"))

		assert.Equal(t, 1, resourceCount(got, "cloudflare_argo_tiered_caching"), got)
		assert.Contains(t, got, `resource "cloudflare_argo_tiered_caching" "t"`)
		assert.Contains(t, got, "from = cloudflare_argo.a\n  to   = cloudflare_argo_tiered_caching.t")
		// The state comes from the move, so the kept resource is not imported.
		assert.Equal(t, 0, importCount(got), got)
	})

	t.Run("same name in the same file", func(t *testing.T) {
		dir := writeTree(t, map[string]string{"main.tf": `
resource "cloudflare_argo" "x" {
  zone_id        = var.zone_id
  tiered_caching = "on"
}

resource "cloudflare_tiered_cache" "x" {
  zone_id    = var.zone_id
  cache_type = "off"
}
`})
		diags := migrateTree(t, dir)
		got := readFile(t, filepath.Join(dir, "main.tf"))

		assert.Equal(t, 1, resourceCount(got, "cloudflare_argo_tiered_caching"), got)
		// The one kept is cloudflare_tiered_cache's, with value "off".
		assert.Regexp(t, `resource "cloudflare_argo_tiered_caching" "x" \{\n\s+zone_id = var.zone_id\n\s+value\s+= "off"`, got)
		assert.Contains(t, summaries(diags), "Action required: conflicting tiered caching for cloudflare_argo.x")
	})

	t.Run("across files in one module", func(t *testing.T) {
		dir := writeTree(t, map[string]string{
			"argo.tf": `
resource "cloudflare_argo" "a" {
  zone_id        = "0da42c8d2132a9ddaf714f9e7c920711"
  smart_routing  = "on"
  tiered_caching = "on"
}
`,
			"cache.tf": `
resource "cloudflare_tiered_cache" "t" {
  zone_id    = "0da42c8d2132a9ddaf714f9e7c920711"
  cache_type = "generic"
}
`})
		migrateTree(t, dir)
		argoOut := readFile(t, filepath.Join(dir, "argo.tf"))
		cacheOut := readFile(t, filepath.Join(dir, "cache.tf"))

		assert.Equal(t, 0, resourceCount(argoOut, "cloudflare_argo_tiered_caching"), argoOut)
		assert.Equal(t, 0, importCount(argoOut), argoOut)
		assert.Equal(t, 1, resourceCount(cacheOut, "cloudflare_argo_tiered_caching"), cacheOut)
		assert.Equal(t, 1, importCount(cacheOut), cacheOut)
	})

	t.Run("conflicting values keep cloudflare_tiered_cache", func(t *testing.T) {
		dir := writeTree(t, map[string]string{"main.tf": `
resource "cloudflare_argo" "a" {
  zone_id        = var.zone_id
  smart_routing  = "on"
  tiered_caching = "off"
}

resource "cloudflare_tiered_cache" "t" {
  zone_id    = var.zone_id
  cache_type = "smart"
}
`})
		diags := migrateTree(t, dir)
		got := readFile(t, filepath.Join(dir, "main.tf"))

		assert.Equal(t, 1, resourceCount(got, "cloudflare_argo_tiered_caching"), got)
		assert.NotContains(t, got, "a_tiered")
		assert.Contains(t, summaries(diags), "Action required: conflicting tiered caching for cloudflare_argo.a")
	})

	// Not provably the same zone: both are kept, and the argo one gets a warning.
	for _, tc := range []struct{ name, argo, cache string }{
		{"different zone_id", `zone_id = var.a`, `zone_id = var.b`},
		{"different for_each", "for_each = var.zones\n  zone_id = each.value", "for_each = var.other\n  zone_id = each.value"},
		{"for_each on one side only", "for_each = var.zones\n  zone_id = each.value", `zone_id = each.value`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeTree(t, map[string]string{"main.tf": `
resource "cloudflare_argo" "a" {
  ` + tc.argo + `
  smart_routing  = "on"
  tiered_caching = "on"
}

resource "cloudflare_tiered_cache" "t" {
  ` + tc.cache + `
  cache_type = "smart"
}
`})
			diags := migrateTree(t, dir)
			got := readFile(t, filepath.Join(dir, "main.tf"))

			assert.Equal(t, 2, resourceCount(got, "cloudflare_argo_tiered_caching"), got)
			s := summaries(diags)
			assert.Contains(t, s, "Check for a second tiered caching resource for cloudflare_argo.a")
			assert.Contains(t, s, "import tiered caching resource for cloudflare_argo.a")
		})
	}

	t.Run("same for_each and zone_id", func(t *testing.T) {
		dir := writeTree(t, map[string]string{"main.tf": `
resource "cloudflare_argo" "a" {
  for_each       = var.zones
  zone_id        = each.value
  smart_routing  = "on"
  tiered_caching = "on"
}

resource "cloudflare_tiered_cache" "t" {
  for_each   = var.zones
  zone_id    = each.value
  cache_type = "smart"
}
`})
		migrateTree(t, dir)
		got := readFile(t, filepath.Join(dir, "main.tf"))
		assert.Equal(t, 1, resourceCount(got, "cloudflare_argo_tiered_caching"), got)
	})

	t.Run("different modules are left alone", func(t *testing.T) {
		dir := writeTree(t, map[string]string{
			"a/main.tf": `
resource "cloudflare_argo" "a" {
  zone_id        = var.zone_id
  smart_routing  = "on"
  tiered_caching = "on"
}
`,
			"b/main.tf": `
resource "cloudflare_tiered_cache" "t" {
  zone_id    = var.zone_id
  cache_type = "smart"
}
`})
		diags := migrateTree(t, dir)
		assert.Equal(t, 1, resourceCount(readFile(t, filepath.Join(dir, "a", "main.tf")), "cloudflare_argo_tiered_caching"))
		assert.Equal(t, 1, resourceCount(readFile(t, filepath.Join(dir, "b", "main.tf")), "cloudflare_argo_tiered_caching"))
		assert.Contains(t, summaries(diags), "Check for a second tiered caching resource for cloudflare_argo.a")
	})

	t.Run("argo alone", func(t *testing.T) {
		dir := writeTree(t, map[string]string{"main.tf": `
resource "cloudflare_argo" "a" {
  zone_id        = var.zone_id
  tiered_caching = "on"
}
`})
		diags := migrateTree(t, dir)
		got := readFile(t, filepath.Join(dir, "main.tf"))
		assert.Equal(t, 1, resourceCount(got, "cloudflare_argo_tiered_caching"), got)
		assert.Contains(t, got, "to   = cloudflare_argo_tiered_caching.a")
		// No cloudflare_tiered_cache anywhere in the run: nothing to warn about.
		assert.NotContains(t, summaries(diags), "Check for a second tiered caching resource")
	})

	// The blank lines left by removed blocks are collapsed, but not blank lines
	// the file already had, such as those inside a heredoc.
	t.Run("heredoc blank lines are kept", func(t *testing.T) {
		heredoc := "locals {\n  script = <<-EOT\n    first\n\n\n\n    second\n  EOT\n}\n"
		dir := writeTree(t, map[string]string{"main.tf": heredoc + `
resource "cloudflare_argo" "a" {
  zone_id        = var.zone_id
  smart_routing  = "on"
  tiered_caching = "on"
}

resource "cloudflare_tiered_cache" "t" {
  zone_id    = var.zone_id
  cache_type = "smart"
}
`})
		migrateTree(t, dir)
		got := readFile(t, filepath.Join(dir, "main.tf"))
		assert.Equal(t, 1, resourceCount(got, "cloudflare_argo_tiered_caching"), got)
		assert.Contains(t, got, "    first\n\n\n\n    second\n", got)
		// Runs up to the longest the file already had (3, in the heredoc) are
		// allowed, as in the pipeline; nothing longer is left behind.
		assert.NotContains(t, got, "\n\n\n\n\n", got)
	})

	// Terraform rejects two moved blocks with the same to, so only the first
	// tiered_caching-only cloudflare_argo is moved to the kept resource.
	t.Run("two tiered_caching-only argo on one zone", func(t *testing.T) {
		dir := writeTree(t, map[string]string{"main.tf": `
resource "cloudflare_argo" "a" {
  zone_id        = var.zone_id
  tiered_caching = "on"
}

resource "cloudflare_argo" "b" {
  zone_id        = var.zone_id
  tiered_caching = "on"
}

resource "cloudflare_tiered_cache" "t" {
  zone_id    = var.zone_id
  cache_type = "smart"
}
`})
		diags := migrateTree(t, dir)
		got := readFile(t, filepath.Join(dir, "main.tf"))

		assert.Equal(t, 1, strings.Count(got, "to   = cloudflare_argo_tiered_caching.t"), got)
		assert.Contains(t, got, "from = cloudflare_argo.a\n  to   = cloudflare_argo_tiered_caching.t")
		assert.Contains(t, got, "from = cloudflare_argo.b\n  to   = cloudflare_argo_tiered_caching.b")
		assert.Contains(t, got, `resource "cloudflare_argo_tiered_caching" "b"`)
		assert.NotContains(t, got, `resource "cloudflare_argo_tiered_caching" "a"`)
		assert.Contains(t, summaries(diags), "Action required: second tiered caching resource for cloudflare_argo.b")
	})

	t.Run("re-run is a no-op", func(t *testing.T) {
		dir := writeTree(t, map[string]string{"main.tf": `
resource "cloudflare_argo" "a" {
  zone_id        = var.zone_id
  smart_routing  = "on"
  tiered_caching = "on"
}

resource "cloudflare_tiered_cache" "t" {
  zone_id    = var.zone_id
  cache_type = "smart"
}
`})
		migrateTree(t, dir)
		first := readFile(t, filepath.Join(dir, "main.tf"))
		migrateTree(t, dir)
		assert.Equal(t, first, readFile(t, filepath.Join(dir, "main.tf")))
	})
}
