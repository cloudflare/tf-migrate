package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/hcl/v2"

	"github.com/cloudflare/tf-migrate/internal/transform"
)

func newTestLogger() hclog.Logger { return hclog.NewNullLogger() }

func TestReplaceResourceTypeRefsSkippingMovedBlocks(t *testing.T) {
	input := `output "keep_old" {
  value = cloudflare_access_policy.app_scoped.id
}

output "rename" {
  value = cloudflare_access_policy.account_level.id
}

removed {
  from = cloudflare_access_policy.app_scoped
  lifecycle {
    destroy = false
  }
}

moved {
  from = cloudflare_access_policy.some_other
  to   = cloudflare_zero_trust_access_policy.some_other
}
`

	excluded := map[string]struct{}{"app_scoped": {}}
	got := replaceResourceTypeRefsSkippingMovedBlocks(
		input,
		"cloudflare_access_policy",
		"cloudflare_zero_trust_access_policy",
		excluded,
	)

	if !contains(got, "cloudflare_access_policy.app_scoped.id") {
		t.Fatalf("expected app_scoped reference to remain old type, got:\n%s", got)
	}

	if !contains(got, "cloudflare_zero_trust_access_policy.account_level.id") {
		t.Fatalf("expected account_level reference to be renamed, got:\n%s", got)
	}

	if !contains(got, "from = cloudflare_access_policy.app_scoped") {
		t.Fatalf("expected removed block from-address to remain unchanged, got:\n%s", got)
	}

	if !contains(got, "from = cloudflare_access_policy.some_other") {
		t.Fatalf("expected moved block from-address to remain unchanged, got:\n%s", got)
	}
}

func TestCollectRemovedRefsByType(t *testing.T) {
	tmp := t.TempDir()
	file := filepath.Join(tmp, "main.tf")

	content := `removed {
  from = cloudflare_access_policy.app_scoped
  lifecycle { destroy = false }
}

removed {
  from = cloudflare_zone_settings_override.legacy
  lifecycle { destroy = false }
}

moved {
  from = cloudflare_access_policy.other
  to   = cloudflare_zero_trust_access_policy.other
}
`

	if err := os.WriteFile(file, []byte(content), 0644); err != nil {
		t.Fatalf("failed writing fixture: %v", err)
	}

	refs, err := collectRemovedRefsByType([]string{file})
	if err != nil {
		t.Fatalf("collectRemovedRefsByType returned error: %v", err)
	}

	if _, ok := refs["cloudflare_access_policy"]["app_scoped"]; !ok {
		t.Fatalf("expected cloudflare_access_policy.app_scoped in removed refs, got: %#v", refs)
	}

	if _, ok := refs["cloudflare_zone_settings_override"]["legacy"]; !ok {
		t.Fatalf("expected cloudflare_zone_settings_override.legacy in removed refs, got: %#v", refs)
	}

	if _, ok := refs["cloudflare_access_policy"]["other"]; ok {
		t.Fatalf("did not expect moved block address to be collected as removed ref: %#v", refs)
	}
}

func TestScanForInvalidAttributeReferences(t *testing.T) {
	refs := []transform.InvalidAttributeReference{
		{
			ResourceType: "cloudflare_zero_trust_tunnel_cloudflared",
			Attribute:    "tunnel_token",
			Suggestion:   "tunnel_token is not a valid attribute; read it from the token data source",
		},
	}

	t.Run("detects_tunnel_token_reference", func(t *testing.T) {
		tmp := t.TempDir()
		file := filepath.Join(tmp, "consumers.tf")
		content := `resource "vault_generic_secret" "token" {
  data_json = jsonencode({
    token = cloudflare_zero_trust_tunnel_cloudflared.my_tunnel.tunnel_token
  })
}
`
		if err := os.WriteFile(file, []byte(content), 0644); err != nil {
			t.Fatalf("writing fixture: %v", err)
		}

		diags := scanForInvalidAttributeReferences(newTestLogger(), []string{file}, refs, nil)
		if len(diags) != 1 {
			t.Fatalf("expected 1 diagnostic, got %d: %v", len(diags), diags)
		}
		if diags[0].Severity != hcl.DiagWarning {
			t.Errorf("expected DiagWarning, got %v", diags[0].Severity)
		}
		if !contains(diags[0].Summary, "tunnel_token") {
			t.Errorf("expected summary to mention tunnel_token, got: %s", diags[0].Summary)
		}
		if !contains(diags[0].Detail, "token data source") {
			t.Errorf("expected detail to mention token data source, got: %s", diags[0].Detail)
		}
	})

	t.Run("no_false_positive_for_valid_attribute", func(t *testing.T) {
		tmp := t.TempDir()
		file := filepath.Join(tmp, "consumers.tf")
		// tunnel_secret is valid — must NOT produce a warning
		content := `resource "vault_generic_secret" "secret" {
  data_json = jsonencode({
    secret = cloudflare_zero_trust_tunnel_cloudflared.my_tunnel.tunnel_secret
  })
}
`
		if err := os.WriteFile(file, []byte(content), 0644); err != nil {
			t.Fatalf("writing fixture: %v", err)
		}

		diags := scanForInvalidAttributeReferences(newTestLogger(), []string{file}, refs, nil)
		if len(diags) != 0 {
			t.Fatalf("expected no diagnostics for valid attribute, got %d: %v", len(diags), diags)
		}
	})

	t.Run("multiple_matches_produce_multiple_warnings", func(t *testing.T) {
		tmp := t.TempDir()
		file := filepath.Join(tmp, "consumers.tf")
		content := `resource "vault_generic_secret" "a" {
  data_json = jsonencode({
    a = cloudflare_zero_trust_tunnel_cloudflared.tunnel_a.tunnel_token
    b = cloudflare_zero_trust_tunnel_cloudflared.tunnel_b.tunnel_token
  })
}
`
		if err := os.WriteFile(file, []byte(content), 0644); err != nil {
			t.Fatalf("writing fixture: %v", err)
		}

		diags := scanForInvalidAttributeReferences(newTestLogger(), []string{file}, refs, nil)
		if len(diags) != 2 {
			t.Fatalf("expected 2 diagnostics (one per match), got %d", len(diags))
		}
	})

	t.Run("no_match_in_unrelated_resource_type", func(t *testing.T) {
		tmp := t.TempDir()
		file := filepath.Join(tmp, "consumers.tf")
		// Different resource type — must not match
		content := `resource "vault_generic_secret" "other" {
  data_json = jsonencode({
    tok = cloudflare_some_other_resource.foo.tunnel_token
  })
}
`
		if err := os.WriteFile(file, []byte(content), 0644); err != nil {
			t.Fatalf("writing fixture: %v", err)
		}

		diags := scanForInvalidAttributeReferences(newTestLogger(), []string{file}, refs, nil)
		if len(diags) != 0 {
			t.Fatalf("expected no diagnostics for different resource type, got %d", len(diags))
		}
	})
}

// TestComputedAttrMappingBoundary runs the cross-file rewrite over references
// to the zone resource and the zone data source. The resource's .zone → .name
// mapping used to match the prefix of the data source's .zone_id, producing
// the nonexistent attribute .name_id.
func TestComputedAttrMappingBoundary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.tf")
	input := `resource "cloudflare_zone" "minimal" {
  name = "example.org"
}

locals {
  domain             = cloudflare_zone.minimal.zone
  zone_name          = data.cloudflare_zone.this.name
  security_header_id = "${data.cloudflare_zone.this.zone_id}/security_header"
}

output "zone_id" {
  value = data.cloudflare_zone.this.zone_id
}
`
	want := `resource "cloudflare_zone" "minimal" {
  name = "example.org"
}

locals {
  domain             = cloudflare_zone.minimal.name
  zone_name          = data.cloudflare_zone.this.name
  security_header_id = "${data.cloudflare_zone.this.id}/security_header"
}

output "zone_id" {
  value = data.cloudflare_zone.this.id
}
`
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := config{configDir: dir, sourceVersion: "v4", targetVersion: "v5"}
	if _, err := applyGlobalPostprocessing(newTestLogger(), cfg, []string{path}); err != nil {
		t.Fatalf("applyGlobalPostprocessing failed: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// TestCrossFileRenamesOnlyRewriteResourceReferences runs the cross-file rewrite
// over addresses that contain a v4 resource type without referring to such a
// resource: variables, modules, locals and outputs named after it, and a data
// source that keeps its type. Renaming those leaves references to things that
// are not declared.
func TestCrossFileRenamesOnlyRewriteResourceReferences(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.tf")
	input := `locals {
  from_variable     = var.cloudflare_record.name
  from_module       = module.cloudflare_tunnel.hostname
  from_local        = local.prod_cloudflare_record.ttl
  from_hyphenated   = local.prod-cloudflare_record.ttl
  from_output       = module.dns.cloudflare_record.www.id
  from_remote_state = data.terraform_remote_state.cloudflare_record.outputs.fqdn
  from_data_source  = data.cloudflare_record.lookup.id
  from_zone_map     = var.cloudflare_zone.primary.zone

  resource_id  = cloudflare_record.www.id
  computed     = cloudflare_record.www.hostname
  interpolated = "${cloudflare_record.www.id}/${cloudflare_tunnel.main.id}"
  negated      = -cloudflare_record.www.ttl
  subtracted   = 600-cloudflare_record.www.ttl
  list         = [cloudflare_record.www,cloudflare_tunnel.main]
  zone_name    = cloudflare_zone.main.zone
  access_app   = data.cloudflare_access_application.app.id
}

import {
  to = module.dns.cloudflare_record.www
  id = "zone/record"
}

import {
  to = module.dns["eu"].module.inner.cloudflare_record.www
  id = "zone/record"
}

import {
  to = module.dns[var.zones[0]].module.inner[each.key].cloudflare_record.www
  id = "zone/record"
}

import {
  to = module.dns["a]b"].cloudflare_record.www
  id = "zone/record"
}

import {
  to = module.dns["a\"b]"].cloudflare_record.www
  id = "zone/record"
}

import {
  to = module.dns[
    "eu"
  ].module.inner.cloudflare_record.www
  id = "zone/record"
}
`
	want := `locals {
  from_variable     = var.cloudflare_record.name
  from_module       = module.cloudflare_tunnel.hostname
  from_local        = local.prod_cloudflare_record.ttl
  from_hyphenated   = local.prod-cloudflare_record.ttl
  from_output       = module.dns.cloudflare_record.www.id
  from_remote_state = data.terraform_remote_state.cloudflare_record.outputs.fqdn
  from_data_source  = data.cloudflare_record.lookup.id
  from_zone_map     = var.cloudflare_zone.primary.zone

  resource_id  = cloudflare_dns_record.www.id
  computed     = cloudflare_dns_record.www.name
  interpolated = "${cloudflare_dns_record.www.id}/${cloudflare_zero_trust_tunnel_cloudflared.main.id}"
  negated      = -cloudflare_dns_record.www.ttl
  subtracted   = 600-cloudflare_dns_record.www.ttl
  list         = [cloudflare_dns_record.www,cloudflare_zero_trust_tunnel_cloudflared.main]
  zone_name    = cloudflare_zone.main.name
  access_app   = data.cloudflare_zero_trust_access_application.app.id
}

import {
  to = module.dns.cloudflare_dns_record.www
  id = "zone/record"
}

import {
  to = module.dns["eu"].module.inner.cloudflare_dns_record.www
  id = "zone/record"
}

import {
  to = module.dns[var.zones[0]].module.inner[each.key].cloudflare_dns_record.www
  id = "zone/record"
}

import {
  to = module.dns["a]b"].cloudflare_dns_record.www
  id = "zone/record"
}

import {
  to = module.dns["a\"b]"].cloudflare_dns_record.www
  id = "zone/record"
}

import {
  to = module.dns[
    "eu"
  ].module.inner.cloudflare_dns_record.www
  id = "zone/record"
}
`
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := config{configDir: dir, sourceVersion: "v4", targetVersion: "v5"}
	if _, err := applyGlobalPostprocessing(newTestLogger(), cfg, []string{path}); err != nil {
		t.Fatalf("applyGlobalPostprocessing failed: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
