package zone_cache_reserve

import (
	"testing"

	"github.com/cloudflare/tf-migrate/internal/testhelpers"
	"github.com/cloudflare/tf-migrate/internal/transform"
)

func TestConfigTransformation(t *testing.T) {
	migrator := NewV4ToV5Migrator()

	tests := []testhelpers.ConfigTestCase{
		{
			Name: "enabled true becomes value on",
			Input: `
resource "cloudflare_zone_cache_reserve" "test" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  enabled = true
}`,
			Expected: `
resource "cloudflare_zone_cache_reserve" "test" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  value   = "on"
}`,
		},
		{
			Name: "enabled false becomes value off",
			Input: `
resource "cloudflare_zone_cache_reserve" "test" {
  zone_id = var.zone_id
  enabled = false
}`,
			Expected: `
resource "cloudflare_zone_cache_reserve" "test" {
  zone_id = var.zone_id
  value   = "off"
}`,
		},
		{
			Name: "expression becomes a conditional",
			Input: `
resource "cloudflare_zone_cache_reserve" "test" {
  zone_id = var.zone_id
  enabled = var.cache_reserve_enabled
}`,
			Expected: `
resource "cloudflare_zone_cache_reserve" "test" {
  zone_id = var.zone_id
  value   = (var.cache_reserve_enabled) ? "on" : "off"
}`,
		},
		{
			Name: "meta-arguments are preserved",
			Input: `
resource "cloudflare_zone_cache_reserve" "test" {
  for_each = toset(var.zone_ids)
  zone_id  = each.value
  enabled  = true
}`,
			Expected: `
resource "cloudflare_zone_cache_reserve" "test" {
  for_each = toset(var.zone_ids)
  zone_id  = each.value
  value    = "on"
}`,
		},
	}

	testhelpers.RunConfigTransformTests(t, tests, migrator)
}

func TestInvalidAttributeReferences(t *testing.T) {
	detector, ok := NewV4ToV5Migrator().(transform.InvalidAttributeReferenceDetector)
	if !ok {
		t.Fatal("migrator does not implement InvalidAttributeReferenceDetector")
	}
	refs := detector.GetInvalidAttributeReferences()
	if len(refs) != 1 || refs[0].ResourceType != "cloudflare_zone_cache_reserve" || refs[0].Attribute != "enabled" || refs[0].Suggestion == "" {
		t.Fatalf("unexpected invalid attribute references: %+v", refs)
	}
}
