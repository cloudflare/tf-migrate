package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloudflare/tf-migrate/internal/accesspolicyphase"
)

// When foo.tf and foo.tofu both exist, Terraform loads foo.tf and OpenTofu
// loads foo.tofu, so the same block in both is one declaration, not two. Each
// test below migrates such a pair and checks that both copies come out as if
// the other didn't exist.

func TestTofuPair_ModuleImports(t *testing.T) {
	const caller = "module \"m\" {\n  source  = \"./mod\"\n  zone_id = \"z-1\"\n}\n"

	t.Run("pair in the child", func(t *testing.T) {
		dir := writeTree(t, map[string]string{
			"main.tf": caller, "mod/zone.tf": settingsModule, "mod/zone.tofu": settingsModule,
		})
		runSymlinkMigration(t, config{configDir: dir, outputDir: dir})
		got := readFile(t, filepath.Join(dir, "main.tf"))
		assert.Equal(t, 1, importCount(got), got)
		for _, f := range []string{"zone.tf", "zone.tofu"} {
			assert.Equal(t, 0, importCount(readFile(t, filepath.Join(dir, "mod", f))), f)
		}
	})

	t.Run("pair in the caller and the child", func(t *testing.T) {
		dir := writeTree(t, map[string]string{
			"main.tf": caller, "main.tofu": caller, "mod/zone.tf": settingsModule, "mod/zone.tofu": settingsModule,
		})
		runSymlinkMigration(t, config{configDir: dir, outputDir: dir})
		for _, f := range []string{"main.tf", "main.tofu"} {
			got := readFile(t, filepath.Join(dir, f))
			assert.Equal(t, 1, importCount(got), "%s:\n%s", f, got)
		}
	})
}

func TestTofuPair_TieredCaching(t *testing.T) {
	const argo = `
resource "cloudflare_argo" "a" {
  zone_id        = var.zone_id
  tiered_caching = "on"
}
`
	const tiered = `
resource "cloudflare_tiered_cache" "t" {
  zone_id    = var.zone_id
  cache_type = "generic"
}
`
	check := func(t *testing.T, dir, argoFile, tieredFile string) {
		t.Helper()
		a := readFile(t, filepath.Join(dir, argoFile))
		assert.Contains(t, a, "from = cloudflare_argo.a\n  to   = cloudflare_argo_tiered_caching.t", argoFile)
		assert.NotContains(t, a, `resource "cloudflare_argo_tiered_caching" "a"`, argoFile)
		o := readFile(t, filepath.Join(dir, tieredFile))
		assert.Contains(t, o, `resource "cloudflare_argo_tiered_caching" "t"`, tieredFile)
		// The state comes from the move, so the kept resource is not imported.
		assert.Equal(t, 0, importCount(o), "%s:\n%s", tieredFile, o)
	}

	t.Run("both resources in one pair", func(t *testing.T) {
		dir := writeTree(t, map[string]string{"main.tf": argo + tiered, "main.tofu": argo + tiered})
		s := summaries(migrateTree(t, dir))
		check(t, dir, "main.tf", "main.tf")
		check(t, dir, "main.tofu", "main.tofu")
		assert.NotContains(t, s, "second tiered caching resource")
	})
	t.Run("only argo paired", func(t *testing.T) {
		dir := writeTree(t, map[string]string{"argo.tf": argo, "argo.tofu": argo, "cache.tf": tiered})
		s := summaries(migrateTree(t, dir))
		check(t, dir, "argo.tf", "cache.tf")
		check(t, dir, "argo.tofu", "cache.tf")
		assert.NotContains(t, s, "second tiered caching resource")
	})
	t.Run("only tiered_cache paired", func(t *testing.T) {
		dir := writeTree(t, map[string]string{"argo.tf": argo, "cache.tf": tiered, "cache.tofu": tiered})
		migrateTree(t, dir)
		check(t, dir, "argo.tf", "cache.tf")
		check(t, dir, "argo.tf", "cache.tofu")
	})
	t.Run("two argos in each file still conflict", func(t *testing.T) {
		src := argo + strings.Replace(argo, `"a"`, `"b"`, 1) + tiered
		dir := writeTree(t, map[string]string{"main.tf": src, "main.tofu": src})
		s := summaries(migrateTree(t, dir))
		check(t, dir, "main.tf", "main.tf")
		check(t, dir, "main.tofu", "main.tofu")
		assert.Contains(t, s, "second tiered caching resource for cloudflare_argo.b")
		assert.NotContains(t, s, "second tiered caching resource for cloudflare_argo.a")
	})
}

func TestTofuPair_AccessPolicyPhases(t *testing.T) {
	const caller = "module \"access\" {\n  source     = \"./mod\"\n  account_id = var.account_id\n}\n"
	root := writeTree(t, map[string]string{
		"main.tf": caller, "main.tofu": caller,
		"mod/access.tf": phasedFixture, "mod/access.tofu": phasedFixture,
	})
	mod := filepath.Join(root, "mod")
	cfg := phasedCfg(root)
	cfg.recursive = true

	out := runWithAnswers(t, cfg)
	assert.NotContains(t, out, "same name")
	assert.NotContains(t, out, "more than once")
	require.Equal(t, accesspolicyphase.Recorded, accesspolicyphase.StateOf(mod))
	rec := readFile(t, filepath.Join(mod, accesspolicyphase.RecordFile))
	assert.Equal(t, 1, strings.Count(rec, "cloudflare_access_policy.allow.id"), rec)

	checkAll(t, mod)
	runWithAnswers(t, cfg)
	require.Equal(t, accesspolicyphase.Frozen, accesspolicyphase.StateOf(mod))

	out = runWithAnswers(t, cfg)
	assert.Contains(t, out, "not converted to reusable yet: allow, by_zone, deny, looped\n")

	convertAll(t, mod)
	runWithAnswers(t, cfg)
	for _, f := range []string{"access.tf", "access.tofu"} {
		m := readFile(t, filepath.Join(mod, f))
		assert.Equal(t, 1, strings.Count(m, `resource "cloudflare_zero_trust_access_policy" "allow"`), f)
		assert.NotContains(t, m, "# tf-migrate:", f)
		assert.NotContains(t, m, "from = cloudflare_access_policy.allow", f)
	}
	c := readFile(t, filepath.Join(root, "tf-migrate-access-policies-access.tf"))
	assert.Equal(t, 1, strings.Count(c, "to = module.access.cloudflare_zero_trust_access_policy.allow"), c)
}

func TestTofuPair_FindLocalModuleCalls(t *testing.T) {
	root := writeTree(t, map[string]string{
		"main.tf":   "module \"a\" {\n  source = \"./a\"\n}\nmodule \"b\" {\n  source = \"./b\"\n}\n",
		"main.tofu": "module \"a\" {\n  source = \"./a\"\n}\nmodule \"other\" {\n  source = \"./b\"\n}\n",
	})
	calls, unsupported, err := findLocalModuleCalls(config{configDir: root, recursive: true})
	require.NoError(t, err)
	assert.Equal(t, "a", calls[filepath.Join(root, "a")].Name)
	// The two CLIs call it by different names, so there is no one address.
	assert.Contains(t, unsupported[filepath.Join(root, "b")], "more than once")
}

func TestTofuPair_PreserveZeroTrustSettings(t *testing.T) {
	const org = "resource \"cloudflare_zero_trust_organization\" \"example\" {\n}\n"
	run := func(t *testing.T, files map[string]string) (string, error) {
		t.Helper()
		files["snapshot.json"] = `{"cloudflare_zero_trust_organization.example":{"mfa_required_for_all_apps":true}}`
		dir := writeTree(t, files)
		cmd := newPreserveZeroTrustSettingsCommand(&config{configDir: dir})
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		cmd.SetArgs([]string{"--snapshot", filepath.Join(dir, "snapshot.json")})
		return dir, cmd.Execute()
	}
	dir, err := run(t, map[string]string{"main.tf": org, "main.tofu": org})
	require.NoError(t, err)
	for _, f := range []string{"main.tf", "main.tofu"} {
		assert.Contains(t, readFile(t, filepath.Join(dir, f)), "mfa_required_for_all_apps = true", f)
	}

	_, err = run(t, map[string]string{"main.tf": org, "other.tofu": org})
	assert.ErrorContains(t, err, "duplicate resource")
}

// Copies that differ would need different imports for each CLI. A caller that
// both load can't have that, so the blocks stay in the module with a warning.
func TestTofuPair_ModuleImportsDiffer(t *testing.T) {
	const caller = "module \"m\" {\n  source  = \"./mod\"\n  zone_id = \"z-1\"\n}\n"
	more := strings.Replace(settingsModule, `always_use_https = "on"`, "always_use_https = \"on\"\n    brotli           = \"on\"", 1)
	const noDefault = "variable \"zone_id\" {}\n\n"
	resourceOnly := strings.TrimPrefix(settingsModule, noDefault)
	require.NotEqual(t, settingsModule, resourceOnly)
	const callerNoArg = "module \"m\" {\n  source = \"./mod\"\n}\n"
	def := func(id string) string { return "variable \"zone_id\" {\n  default = \"" + id + "\"\n}\n" }

	for name, files := range map[string]map[string]string{
		"an extra resource in one copy": {"main.tf": caller, "mod/zone.tf": settingsModule, "mod/zone.tofu": more},
		"different ids": {
			"main.tf": caller, "mod/zone.tf": settingsModule,
			"mod/zone.tofu": strings.Replace(settingsModule, "= var.zone_id", `= "z-2"`, 1),
		},
		"different variable defaults": {
			"main.tf": callerNoArg, "mod/zone.tf": resourceOnly,
			"mod/variables.tf": def("z-1"), "mod/variables.tofu": def("z-2"),
		},
		"a pair and an unpaired .tofu file": {
			"main.tf": caller, "mod/zone.tf": settingsModule, "mod/zone.tofu": settingsModule,
			"mod/extra.tofu": strings.Replace(resourceOnly, `"s"`, `"extra"`, 1),
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeTree(t, files)
			s := summaries(migrateTree(t, dir))
			got := readFile(t, filepath.Join(dir, "main.tf"))
			assert.Equal(t, 0, importCount(got), got)
			assert.NotEqual(t, 0, importCount(readFile(t, filepath.Join(dir, "mod", "zone.tf"))))
			assert.Contains(t, s, "Action required: move")
		})
	}

	t.Run("a caller pair gets each copy's own imports", func(t *testing.T) {
		dir := writeTree(t, map[string]string{
			"main.tf": caller, "main.tofu": caller, "mod/zone.tf": settingsModule, "mod/zone.tofu": more,
		})
		migrateTree(t, dir)
		assert.Equal(t, 1, importCount(readFile(t, filepath.Join(dir, "main.tf"))))
		assert.Equal(t, 2, importCount(readFile(t, filepath.Join(dir, "main.tofu"))))
	})

	t.Run("a caller pair and an unpaired .tofu file in the child", func(t *testing.T) {
		dir := writeTree(t, map[string]string{
			"main.tf": caller, "main.tofu": caller, "mod/zone.tf": settingsModule,
			"mod/extra.tofu": strings.Replace(resourceOnly, `"s"`, `"extra"`, 1),
		})
		migrateTree(t, dir)
		got := readFile(t, filepath.Join(dir, "main.tf"))
		assert.Equal(t, 1, importCount(got), got)
		assert.NotContains(t, got, "extra_always_use_https")
		assert.Equal(t, 2, importCount(readFile(t, filepath.Join(dir, "main.tofu"))))
	})

	t.Run("OpenTofu only, without pairs", func(t *testing.T) {
		dir := writeTree(t, map[string]string{
			"main.tf": callerNoArg, "mod/zone.tofu": resourceOnly, "mod/variables.tofu": def("z-1"),
		})
		migrateTree(t, dir)
		got := readFile(t, filepath.Join(dir, "main.tf"))
		assert.Equal(t, 1, importCount(got), got)
		assert.Contains(t, got, `id = "z-1/always_use_https"`)
	})
}

// argo.tf is loaded by both CLIs, but only one of them has the resource it
// would be merged into.
func TestTofuPair_TieredCachingDiffers(t *testing.T) {
	const argo = "resource \"cloudflare_argo\" \"a\" {\n  zone_id        = var.zone_id\n  tiered_caching = \"on\"\n}\n"
	const tiered = "resource \"cloudflare_tiered_cache\" \"t\" {\n  zone_id    = var.zone_id\n  cache_type = \"generic\"\n}\n"
	for name, other := range map[string]string{
		"missing": "locals {}\n",
		"renamed": strings.Replace(tiered, `"t"`, `"u"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeTree(t, map[string]string{"argo.tf": argo, "cache.tf": tiered, "cache.tofu": other})
			s := summaries(migrateTree(t, dir))
			got := readFile(t, filepath.Join(dir, "argo.tf"))
			assert.Contains(t, got, `resource "cloudflare_argo_tiered_caching" "a"`)
			assert.Contains(t, got, "to   = cloudflare_argo_tiered_caching.a")
			assert.Equal(t, 1, importCount(readFile(t, filepath.Join(dir, "cache.tf"))))
			assert.Contains(t, s, "Check for a second tiered caching resource for cloudflare_argo.a")
		})
	}
	t.Run("only one copy conflicts with the argo value", func(t *testing.T) {
		off := strings.Replace(tiered, `"generic"`, `"off"`, 1)
		dir := writeTree(t, map[string]string{"argo.tf": argo, "cache.tf": tiered, "cache.tofu": off})
		diags := migrateTree(t, dir)
		assert.Contains(t, summaries(diags), "conflicting tiered caching for cloudflare_argo.a")
	})
	t.Run("OpenTofu only, without pairs", func(t *testing.T) {
		dir := writeTree(t, map[string]string{"argo.tf": argo, "cache.tofu": tiered})
		migrateTree(t, dir)
		assert.Contains(t, readFile(t, filepath.Join(dir, "argo.tf")), "to   = cloudflare_argo_tiered_caching.t")
	})
}
