package workers_custom_domain

import (
	"slices"
	"strings"
	"testing"

	"github.com/cloudflare/tf-migrate/internal/testhelpers"
	"github.com/cloudflare/tf-migrate/internal/transform"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"
)

func TestV4ToV5ConfigTransformation(t *testing.T) {
	migrator := NewV4ToV5Migrator()

	tests := []testhelpers.ConfigTestCase{
		{
			Name: "rename resource type with attributes passthrough",
			Input: `resource "cloudflare_worker_domain" "example" {
  account_id = "f037e56e89293a057740de681ac9abbe"
  zone_id    = "023e105f4ecef8ad9ca31a8372d0c353"
  hostname   = "api.example.com"
  service    = "my-worker"
  environment = "production"
}`,
			Expected: `resource "cloudflare_workers_custom_domain" "example" {
  account_id = "f037e56e89293a057740de681ac9abbe"
  zone_id    = "023e105f4ecef8ad9ca31a8372d0c353"
  hostname   = "api.example.com"
  service    = "my-worker"
  environment = "production"
}

moved {
  from = cloudflare_worker_domain.example
  to   = cloudflare_workers_custom_domain.example
}`,
		},
		{
			Name: "preserve meta arguments",
			Input: `resource "cloudflare_worker_domain" "domains" {
  for_each = toset(["api.example.com", "admin.example.com"])

  account_id = "f037e56e89293a057740de681ac9abbe"
  hostname   = each.value
  service    = "my-worker"
}`,
			Expected: `resource "cloudflare_workers_custom_domain" "domains" {
  for_each = toset(["api.example.com", "admin.example.com"])

  account_id = "f037e56e89293a057740de681ac9abbe"
  hostname   = each.value
  service    = "my-worker"
}

moved {
  from = cloudflare_worker_domain.domains
  to   = cloudflare_workers_custom_domain.domains
}`,
		},
		{
			Name: "plural v4 alias is renamed with a moved block",
			Input: `resource "cloudflare_workers_domain" "alias" {
  account_id  = "f037e56e89293a057740de681ac9abbe"
  zone_id     = "023e105f4ecef8ad9ca31a8372d0c353"
  hostname    = "app.example.com"
  service     = "my-worker"
  environment = "production"
}`,
			Expected: `resource "cloudflare_workers_custom_domain" "alias" {
  account_id  = "f037e56e89293a057740de681ac9abbe"
  zone_id     = "023e105f4ecef8ad9ca31a8372d0c353"
  hostname    = "app.example.com"
  service     = "my-worker"
  environment = "production"
}

moved {
  from = cloudflare_workers_domain.alias
  to   = cloudflare_workers_custom_domain.alias
}`,
		},
	}

	testhelpers.RunConfigTransformTests(t, tests, migrator)
}

func TestCanHandleBothV4Names(t *testing.T) {
	m := &V4ToV5Migrator{}
	for _, name := range []string{"cloudflare_worker_domain", "cloudflare_workers_domain"} {
		if !m.CanHandle(name) {
			t.Errorf("CanHandle(%q) = false", name)
		}
	}
	if m.CanHandle("cloudflare_workers_custom_domain") {
		t.Error("CanHandle(cloudflare_workers_custom_domain) = true")
	}
}

// Cross-file references are rewritten from GetResourceRename, so both v4
// names must map to the v5 type.
func TestResourceRenameCoversBothV4Names(t *testing.T) {
	oldTypes, newType := NewV4ToV5Migrator().(transform.ResourceRenamer).GetResourceRename()
	if newType != "cloudflare_workers_custom_domain" {
		t.Errorf("new type = %q", newType)
	}
	for _, name := range []string{"cloudflare_worker_domain", "cloudflare_workers_domain"} {
		if !slices.Contains(oldTypes, name) {
			t.Errorf("old types %v missing %q", oldTypes, name)
		}
	}
}

// The v5 provider can't move state from the plural alias, so only the alias
// gets a warning.
func TestAliasMovedBlockWarning(t *testing.T) {
	for _, tt := range []struct {
		resourceType string
		wantWarning  bool
	}{
		{"cloudflare_worker_domain", false},
		{"cloudflare_workers_domain", true},
	} {
		t.Run(tt.resourceType, func(t *testing.T) {
			file, diags := hclwrite.ParseConfig([]byte(`resource "`+tt.resourceType+`" "d" {
  account_id = "f037e56e89293a057740de681ac9abbe"
  hostname   = "app.example.com"
  service    = "my-worker"
  zone_id    = "023e105f4ecef8ad9ca31a8372d0c353"
}`), "main.tf", hcl.InitialPos)
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			ctx := &transform.Context{}
			if _, err := (&V4ToV5Migrator{}).TransformConfig(ctx, file.Body().Blocks()[0]); err != nil {
				t.Fatal(err)
			}
			if !tt.wantWarning {
				if len(ctx.Diagnostics) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", ctx.Diagnostics)
				}
				return
			}
			if len(ctx.Diagnostics) != 1 || ctx.Diagnostics[0].Severity != hcl.DiagWarning {
				t.Fatalf("expected one warning, got %+v", ctx.Diagnostics)
			}
			d := ctx.Diagnostics[0]
			for _, want := range []string{"cloudflare_workers_custom_domain.d", "from = cloudflare_workers_domain.d", `id = "<account_id>/<domain_id>"`} {
				if !strings.Contains(d.Summary+d.Detail, want) {
					t.Errorf("warning missing %q:\n%s\n%s", want, d.Summary, d.Detail)
				}
			}
		})
	}
}
