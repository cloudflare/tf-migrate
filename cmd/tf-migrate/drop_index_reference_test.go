package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// saas_app, scim_config, cors_headers, and landing_page_design were blocks in v4, so references index them
// with [0]. v5 makes them single nested attributes, and the index has to go.
func TestDropIndexAttributeReferences(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.tf")
	input := `resource "cloudflare_zero_trust_access_application" "saas" {
  account_id = var.account_id
  type       = "saas"
}

resource "cloudflare_access_application" "legacy" {
  account_id = var.account_id
  type       = "saas"
}

resource "cloudflare_zero_trust_access_application" "counted" {
  count      = 2
  account_id = var.account_id
  type       = "saas"
}

resource "cloudflare_zero_trust_access_application" "each" {
  for_each   = var.apps
  account_id = var.account_id
  type       = "saas"
}

output "direct"    { value = cloudflare_zero_trust_access_application.saas.saas_app[0].auth_type }
output "dot_index" { value = cloudflare_zero_trust_access_application.saas.saas_app.0.client_id }
output "spaced"    { value = cloudflare_zero_trust_access_application.saas.saas_app[ 0 ].sp_entity_id }
output "legacy"    { value = cloudflare_access_application.legacy.saas_app[0].idp_entity_id }
output "counted"   { value = cloudflare_zero_trust_access_application.counted[1].saas_app[0].sso_endpoint }
output "for_each"  { value = [for a in cloudflare_zero_trust_access_application.each : a.saas_app[0].client_id] }
output "scim"      { value = cloudflare_zero_trust_access_application.saas.scim_config[0].remote_uri }
output "cors"      { value = cloudflare_zero_trust_access_application.saas.cors_headers[0].allowed_methods }
output "cors_dot"  { value = cloudflare_zero_trust_access_application.saas.cors_headers.0.max_age }
output "landing"   { value = cloudflare_zero_trust_access_application.saas.landing_page_design[0].title }
output "land_dot"  { value = cloudflare_zero_trust_access_application.saas.landing_page_design.0.image_url }
output "whole"     { value = cloudflare_zero_trust_access_application.saas.saas_app }
output "other"     { value = cloudflare_zero_trust_access_application.saas.domain }
`
	if err := os.WriteFile(path, []byte(input), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config{configDir: dir, sourceVersion: "v4", targetVersion: "v5"}
	if _, err := applyGlobalPostprocessing(newTestLogger(), cfg, []string{path}); err != nil {
		t.Fatalf("applyGlobalPostprocessing failed: %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)

	for _, want := range []string{
		`cloudflare_zero_trust_access_application.saas.saas_app.auth_type`,
		`cloudflare_zero_trust_access_application.saas.saas_app.client_id`,
		`cloudflare_zero_trust_access_application.saas.saas_app.sp_entity_id`,
		`cloudflare_zero_trust_access_application.legacy.saas_app.idp_entity_id`,
		`cloudflare_zero_trust_access_application.counted[1].saas_app.sso_endpoint`,
		`[for a in cloudflare_zero_trust_access_application.each : a.saas_app.client_id]`,
		`cloudflare_zero_trust_access_application.saas.scim_config.remote_uri`,
		`cloudflare_zero_trust_access_application.saas.cors_headers.allowed_methods`,
		`cloudflare_zero_trust_access_application.saas.cors_headers.max_age`,
		`cloudflare_zero_trust_access_application.saas.landing_page_design.title`,
		`cloudflare_zero_trust_access_application.saas.landing_page_design.image_url`,
		`value = cloudflare_zero_trust_access_application.saas.saas_app }`,
		`cloudflare_zero_trust_access_application.saas.domain`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "[0]") || strings.Contains(got, "[ 0 ]") || strings.Contains(got, ".0.") {
		t.Errorf("index left on a reference:\n%s", got)
	}
}

// A v4 guard like length(x.saas_app) > 0 counted a block list of zero or one
// items. In v5 the attribute is a nullable object, and length() errors on null,
// so the guard counts a splat, which is empty for null and one item otherwise.
func TestDropIndexAttributeLengthGuards(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.tf")
	input := `resource "cloudflare_zero_trust_access_application" "app" {
  account_id = var.account_id
  type       = "self_hosted"
}

resource "cloudflare_access_application" "legacy" {
  account_id = var.account_id
  type       = "self_hosted"
}

resource "cloudflare_zero_trust_access_application" "counted" {
  count      = 2
  account_id = var.account_id
  type       = "saas"
}

output "guard"   { value = length(cloudflare_zero_trust_access_application.app.saas_app) > 0 ? cloudflare_zero_trust_access_application.app.saas_app[0].client_id : null }
output "legacy"  { value = length(cloudflare_access_application.legacy.saas_app) == 0 }
output "counted" { value = length(cloudflare_zero_trust_access_application.counted[1].saas_app) }
output "for"     { value = [for a in cloudflare_zero_trust_access_application.counted : a.saas_app[0].client_id if length(a.saas_app) > 0] }
output "scim"    { value = length(cloudflare_zero_trust_access_application.app.scim_config) }
output "cors"    { value = length( cloudflare_zero_trust_access_application.app.cors_headers ) }
output "landing" { value = length(cloudflare_zero_trust_access_application.app.landing_page_design) }
output "methods" { value = length(cloudflare_zero_trust_access_application.app.cors_headers[0].allowed_methods) }
output "splat"   { value = length(cloudflare_zero_trust_access_application.counted[*].saas_app) }
output "domain"  { value = length(cloudflare_zero_trust_access_application.app.domain) }
output "local"   { value = length(local.saas_app) }
`
	if err := os.WriteFile(path, []byte(input), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config{configDir: dir, sourceVersion: "v4", targetVersion: "v5"}
	if _, err := applyGlobalPostprocessing(newTestLogger(), cfg, []string{path}); err != nil {
		t.Fatalf("applyGlobalPostprocessing failed: %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)

	for _, want := range []string{
		`value = length(cloudflare_zero_trust_access_application.app.saas_app[*]) > 0 ? cloudflare_zero_trust_access_application.app.saas_app.client_id : null }`,
		`value = length(cloudflare_zero_trust_access_application.legacy.saas_app[*]) == 0 }`,
		`value = length(cloudflare_zero_trust_access_application.counted[1].saas_app[*]) }`,
		`a.saas_app.client_id if length(a.saas_app[*]) > 0]`,
		`value = length(cloudflare_zero_trust_access_application.app.scim_config[*]) }`,
		`value = length( cloudflare_zero_trust_access_application.app.cors_headers[*] ) }`,
		`value = length(cloudflare_zero_trust_access_application.app.landing_page_design[*]) }`,
		// Not a guard on the attribute itself, or not one we can rewrite safely.
		`value = length(cloudflare_zero_trust_access_application.app.cors_headers.allowed_methods) }`,
		`value = length(cloudflare_zero_trust_access_application.counted[*].saas_app) }`,
		`value = length(cloudflare_zero_trust_access_application.app.domain) }`,
		`value = length(local.saas_app) }`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// The rewrite only touches the attribute name, so a "*" inside an index isn't
// taken for a splat, and references inside the index are still rewritten.
func TestDropIndexAttributeLengthGuards_Index(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.tf")
	input := `output "star"  { value = length(cloudflare_zero_trust_access_application.apps["*.example.com"].saas_app) }
output "math"  { value = length(cloudflare_zero_trust_access_application.apps[count.index * 2].saas_app) }
output "inner" { value = length(cloudflare_zero_trust_access_application.apps[data.cloudflare_zones.main.zones[0].name].saas_app) }
output "both"  { value = length(cloudflare_zero_trust_access_application.apps[cloudflare_zero_trust_access_application.x.saas_app[0].name].saas_app) > 0 }
output "attr"  { value = length(cloudflare_zero_trust_access_application.apps.*.saas_app) }
`
	want := `output "star"  { value = length(cloudflare_zero_trust_access_application.apps["*.example.com"].saas_app[*]) }
output "math"  { value = length(cloudflare_zero_trust_access_application.apps[count.index * 2].saas_app[*]) }
output "inner" { value = length(cloudflare_zero_trust_access_application.apps[data.cloudflare_zones.main.result[0].name].saas_app[*]) }
output "both"  { value = length(cloudflare_zero_trust_access_application.apps[cloudflare_zero_trust_access_application.x.saas_app.name].saas_app[*]) > 0 }
output "attr"  { value = length(cloudflare_zero_trust_access_application.apps.*.saas_app) }
`
	if err := os.WriteFile(path, []byte(input), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config{configDir: filepath.Dir(path), sourceVersion: "v4", targetVersion: "v5"}
	// The second run checks that migrated guards are left alone.
	for i := 0; i < 2; i++ {
		if _, err := applyGlobalPostprocessing(newTestLogger(), cfg, []string{path}); err != nil {
			t.Fatalf("applyGlobalPostprocessing failed: %v", err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(b); got != want {
			t.Errorf("run %d: want:\n%s\ngot:\n%s", i+1, want, got)
		}
	}
}

// In v4, one(x.saas_app) returned the block or null, and a for expression over
// x.saas_app looped zero or one times. In v5 the attribute is an object or
// null: one() errors on both, and a for expression loops over the object's
// attribute values (or errors on null). one() becomes the reference itself,
// and a splat rebuilds the zero- or one-element list for the rest.
func TestDropIndexAttributeOneAndFor(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.tf")
	input := `resource "cloudflare_zero_trust_access_application" "app" {
  account_id = var.account_id
  type       = "saas"
}

resource "cloudflare_access_application" "legacy" {
  account_id = var.account_id
  type       = "self_hosted"
}

resource "cloudflare_zero_trust_access_application" "counted" {
  count      = 2
  account_id = var.account_id
  type       = "saas"
}

resource "cloudflare_zero_trust_access_policy" "policy" {
  dynamic "include" {
    for_each = cloudflare_zero_trust_access_application.app.scim_config
    content {
      email = [include.value.remote_uri]
    }
  }
}

output "one"       { value = one(cloudflare_zero_trust_access_application.app.saas_app).client_id }
output "one_whole" { value = one(cloudflare_access_application.legacy.saas_app) }
output "one_count" { value = one(cloudflare_zero_trust_access_application.counted[1].scim_config) }
output "one_loop"  { value = [for a in cloudflare_zero_trust_access_application.counted : one(a.cors_headers)] }
output "for"       { value = [for s in cloudflare_zero_trust_access_application.app.saas_app : s.client_id] }
output "for_if"    { value = [for s in cloudflare_zero_trust_access_application.app.landing_page_design : s.title if s.title != ""] }
output "for_idx"   { value = [for i, s in cloudflare_zero_trust_access_application.app.saas_app : "${i}:${s.client_id}"] }
output "for_map"   { value = { for s in cloudflare_zero_trust_access_application.app.saas_app : s.client_id => s.auth_type } }
output "one_for"   { value = one([for s in cloudflare_zero_trust_access_application.app.cors_headers : s.max_age]) }
output "methods"   { value = [for m in cloudflare_zero_trust_access_application.app.cors_headers[0].allowed_methods : lower(m)] }
output "star_key"  { value = one(cloudflare_zero_trust_access_application.keyed["*.example.com"].saas_app) }
output "one_inner" { value = one(cloudflare_zero_trust_access_application.keyed[data.cloudflare_zones.main.zones[0].name].saas_app) }
output "parens"    { value = one((cloudflare_zero_trust_access_application.app.saas_app)) }
output "for_paren" { value = [for s in (cloudflare_zero_trust_access_application.app.scim_config) : s.remote_uri] }
output "splat"     { value = one(cloudflare_zero_trust_access_application.counted[*].saas_app) }
output "local"     { value = one(local.saas_app) }
output "domain"    { value = [for d in cloudflare_zero_trust_access_application.app.self_hosted_domains : d] }
`
	if err := os.WriteFile(path, []byte(input), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config{configDir: dir, sourceVersion: "v4", targetVersion: "v5"}
	if _, err := applyGlobalPostprocessing(newTestLogger(), cfg, []string{path}); err != nil {
		t.Fatalf("applyGlobalPostprocessing failed: %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)

	app := "cloudflare_zero_trust_access_application.app"
	for _, want := range []string{
		`for_each = ` + app + `.scim_config[*]`,
		`value = ` + app + `.saas_app.client_id }`,
		`value = cloudflare_zero_trust_access_application.legacy.saas_app }`,
		`value = cloudflare_zero_trust_access_application.counted[1].scim_config }`,
		`[for a in cloudflare_zero_trust_access_application.counted : a.cors_headers]`,
		`[for s in ` + app + `.saas_app[*] : s.client_id]`,
		`[for s in ` + app + `.landing_page_design[*] : s.title if s.title != ""]`,
		`[for i, s in ` + app + `.saas_app[*] : "${i}:${s.client_id}"]`,
		`{ for s in ` + app + `.saas_app[*] : s.client_id => s.auth_type }`,
		`one([for s in ` + app + `.cors_headers[*] : s.max_age])`,
		`value = cloudflare_zero_trust_access_application.keyed["*.example.com"].saas_app }`,
		`value = cloudflare_zero_trust_access_application.keyed[data.cloudflare_zones.main.result[0].name].saas_app }`,
		`value = (` + app + `.saas_app) }`,
		`[for s in (` + app + `.scim_config[*]) : s.remote_uri]`,
		// Still lists in v5, or not a reference we can rewrite safely.
		`[for m in ` + app + `.cors_headers.allowed_methods : lower(m)]`,
		`value = one(cloudflare_zero_trust_access_application.counted[*].saas_app) }`,
		`value = one(local.saas_app) }`,
		`[for d in ` + app + `.self_hosted_domains : d]`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}
