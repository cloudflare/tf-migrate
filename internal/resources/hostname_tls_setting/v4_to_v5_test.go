package hostname_tls_setting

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
			Name: "setting becomes setting_id, value unchanged",
			Input: `
resource "cloudflare_hostname_tls_setting" "test" {
  zone_id  = "0da42c8d2132a9ddaf714f9e7c920711"
  hostname = "app.example.com"
  setting  = "min_tls_version"
  value    = "1.2"
}`,
			Expected: `
resource "cloudflare_hostname_tls_setting" "test" {
  zone_id    = "0da42c8d2132a9ddaf714f9e7c920711"
  hostname   = "app.example.com"
  value      = "1.2"
  setting_id = "min_tls_version"
}`,
		},
		{
			Name: "expressions and meta-arguments are preserved",
			Input: `
resource "cloudflare_hostname_tls_setting" "test" {
  for_each = toset(var.hostnames)
  zone_id  = var.zone_id
  hostname = each.value
  setting  = var.setting
  value    = "on"
}`,
			Expected: `
resource "cloudflare_hostname_tls_setting" "test" {
  for_each   = toset(var.hostnames)
  zone_id    = var.zone_id
  hostname   = each.value
  value      = "on"
  setting_id = var.setting
}`,
		},
	}

	testhelpers.RunConfigTransformTests(t, tests, migrator)
}

func TestReimportWarning(t *testing.T) {
	cases := []struct {
		name, src, wantID string
	}{
		{
			name: "literals fill the import ID",
			src: `resource "cloudflare_hostname_tls_setting" "lit" {
  zone_id  = "0da42c8d2132a9ddaf714f9e7c920711"
  hostname = "app.example.com"
  setting  = "http2"
  value    = "on"
}`,
			wantID: `id = "0da42c8d2132a9ddaf714f9e7c920711/http2/app.example.com"`,
		},
		{
			name: "expressions become placeholders",
			src: `resource "cloudflare_hostname_tls_setting" "expr" {
  zone_id  = var.zone_id
  hostname = "app.${var.domain}"
  setting  = "http2"
  value    = "on"
}`,
			wantID: `id = "<zone_id>/http2/<hostname>"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, diags := hclwrite.ParseConfig([]byte(tc.src), "main.tf", hcl.InitialPos)
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			ctx := &transform.Context{FilePath: "main.tf"}
			if _, err := NewV4ToV5Migrator().TransformConfig(ctx, f.Body().Blocks()[0]); err != nil {
				t.Fatal(err)
			}
			if len(ctx.Diagnostics) != 1 || ctx.Diagnostics[0].Severity != hcl.DiagWarning {
				t.Fatalf("want one warning, got %+v", ctx.Diagnostics)
			}
			if d := ctx.Diagnostics[0].Detail; !strings.Contains(d, tc.wantID) {
				t.Fatalf("detail missing %q:\n%s", tc.wantID, d)
			}
		})
	}
}

func TestRepeatedResourceImportHint(t *testing.T) {
	cases := []struct {
		name, meta, want, dontWant string
	}{
		{"for_each", "for_each = var.hostnames", "test[each.key]", "test[0]"},
		{"count", "count = length(var.hostnames)", "test[0]", "each.key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := `resource "cloudflare_hostname_tls_setting" "test" {
  ` + tc.meta + `
  zone_id  = var.zone_id
  hostname = var.hostname
  setting  = "http2"
  value    = "on"
}`
			f, diags := hclwrite.ParseConfig([]byte(src), "main.tf", hcl.InitialPos)
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			ctx := &transform.Context{FilePath: "main.tf"}
			if _, err := NewV4ToV5Migrator().TransformConfig(ctx, f.Body().Blocks()[0]); err != nil {
				t.Fatal(err)
			}
			if d := ctx.Diagnostics[0].Detail; !strings.Contains(d, tc.want) || strings.Contains(d, tc.dontWant) {
				t.Fatalf("want %q and not %q in:\n%s", tc.want, tc.dontWant, d)
			}
		})
	}
}

func TestInvalidAttributeReferences(t *testing.T) {
	refs := NewV4ToV5Migrator().(transform.InvalidAttributeReferenceDetector).GetInvalidAttributeReferences()
	if len(refs) != 1 || refs[0].Attribute != "id" || !refs[0].ReviewOnly {
		t.Fatalf("unexpected invalid attribute references: %+v", refs)
	}
}

func TestAttributeRenames(t *testing.T) {
	renamer, ok := NewV4ToV5Migrator().(transform.AttributeRenamer)
	if !ok {
		t.Fatal("migrator does not implement AttributeRenamer")
	}
	r := renamer.GetAttributeRenames()
	if len(r) != 1 || r[0].OldAttribute != "setting" || r[0].NewAttribute != "setting_id" {
		t.Fatalf("unexpected renames: %+v", r)
	}
}
