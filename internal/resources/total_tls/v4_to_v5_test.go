package total_tls

import (
	"testing"

	"github.com/cloudflare/tf-migrate/internal/testhelpers"
)

func TestConfigTransformation(t *testing.T) {
	migrator := NewV4ToV5Migrator()

	// v5 accepts the v4 config as is, so every case expects its input back.
	unchanged := func(name, config string) testhelpers.ConfigTestCase {
		return testhelpers.ConfigTestCase{Name: name, Input: config, Expected: config}
	}

	tests := []testhelpers.ConfigTestCase{
		unchanged("enabled only", `
resource "cloudflare_total_tls" "test" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  enabled = true
}`),
		unchanged("certificate authority is kept", `
resource "cloudflare_total_tls" "test" {
  zone_id               = var.zone_id
  enabled               = true
  certificate_authority = "lets_encrypt"
}`),
		unchanged("enabled expression is kept", `
resource "cloudflare_total_tls" "test" {
  zone_id               = var.zone_id
  enabled               = var.total_tls_enabled
  certificate_authority = var.total_tls_ca
}`),
		unchanged("meta-arguments are preserved", `
resource "cloudflare_total_tls" "test" {
  for_each = toset(var.zone_ids)
  zone_id  = each.value
  enabled  = false
}`),
	}

	testhelpers.RunConfigTransformTests(t, tests, migrator)
}
