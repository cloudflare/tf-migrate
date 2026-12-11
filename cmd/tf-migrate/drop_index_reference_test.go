package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// saas_app and scim_config were blocks in v4, so references index them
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
		`value = cloudflare_zero_trust_access_application.saas.saas_app }`,
		`cloudflare_zero_trust_access_application.saas.domain`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "saas_app[") || strings.Contains(got, "scim_config[") || strings.Contains(got, "saas_app.0") {
		t.Errorf("index left on a reference:\n%s", got)
	}
}
