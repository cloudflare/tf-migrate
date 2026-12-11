package zero_trust_access_short_lived_certificate

import (
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal/testhelpers"
	"github.com/cloudflare/tf-migrate/internal/transform"
)

func TestConfigTransformation(t *testing.T) {
	migrator := NewV4ToV5Migrator()

	tests := []testhelpers.ConfigTestCase{
		{
			Name: "current v4 name renames application_id only",
			Input: `
resource "cloudflare_zero_trust_access_short_lived_certificate" "test" {
  account_id     = "f037e56e89293a057740de681ac9abbe"
  application_id = cloudflare_zero_trust_access_application.app.id
}`,
			Expected: `
resource "cloudflare_zero_trust_access_short_lived_certificate" "test" {
  account_id = "f037e56e89293a057740de681ac9abbe"
  app_id     = cloudflare_zero_trust_access_application.app.id
}`,
		},
		{
			Name: "zone-scoped certificate",
			Input: `
resource "cloudflare_zero_trust_access_short_lived_certificate" "test" {
  zone_id        = "0da42c8d2132a9ddaf714f9e7c920711"
  application_id = "6cd6cea3-3ef2-4542-9aea-85a0bbcd5414"
}`,
			Expected: `
resource "cloudflare_zero_trust_access_short_lived_certificate" "test" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  app_id  = "6cd6cea3-3ef2-4542-9aea-85a0bbcd5414"
}`,
		},
		{
			Name: "legacy name is renamed with a moved block",
			Input: `
resource "cloudflare_access_ca_certificate" "legacy" {
  account_id     = "f037e56e89293a057740de681ac9abbe"
  application_id = "6cd6cea3-3ef2-4542-9aea-85a0bbcd5414"
}`,
			Expected: `
resource "cloudflare_zero_trust_access_short_lived_certificate" "legacy" {
  account_id = "f037e56e89293a057740de681ac9abbe"
  app_id     = "6cd6cea3-3ef2-4542-9aea-85a0bbcd5414"
}
moved {
  from = cloudflare_access_ca_certificate.legacy
  to   = cloudflare_zero_trust_access_short_lived_certificate.legacy
}`,
		},
		{
			Name: "meta-arguments are preserved",
			Input: `
resource "cloudflare_access_ca_certificate" "each" {
  for_each       = toset(var.app_ids)
  account_id     = var.account_id
  application_id = each.value
}`,
			Expected: `
resource "cloudflare_zero_trust_access_short_lived_certificate" "each" {
  for_each   = toset(var.app_ids)
  account_id = var.account_id
  app_id     = each.value
}
moved {
  from = cloudflare_access_ca_certificate.each
  to   = cloudflare_zero_trust_access_short_lived_certificate.each
}`,
		},
	}

	testhelpers.RunConfigTransformTests(t, tests, migrator)
}

func TestProviderVersionWarning(t *testing.T) {
	file, diags := hclwrite.ParseConfig([]byte(`
resource "cloudflare_access_ca_certificate" "w" {
  account_id     = "f037e56e89293a057740de681ac9abbe"
  application_id = "6cd6cea3-3ef2-4542-9aea-85a0bbcd5414"
}`), "main.tf", hcl.InitialPos)
	if diags.HasErrors() {
		t.Fatal(diags)
	}
	ctx := &transform.Context{}
	if _, err := NewV4ToV5Migrator().TransformConfig(ctx, file.Body().Blocks()[0]); err != nil {
		t.Fatal(err)
	}
	if len(ctx.Diagnostics) != 1 || ctx.Diagnostics[0].Severity != hcl.DiagWarning || !strings.Contains(ctx.Diagnostics[0].Summary, "v5.22.0") {
		t.Fatalf("expected one v5.22.0 warning, got %+v", ctx.Diagnostics)
	}
}
