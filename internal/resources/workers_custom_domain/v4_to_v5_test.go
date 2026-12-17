package workers_custom_domain

import (
	"slices"
	"testing"

	"github.com/cloudflare/tf-migrate/internal/testhelpers"
	"github.com/cloudflare/tf-migrate/internal/transform"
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
	m := NewV4ToV5Migrator()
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
