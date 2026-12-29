package load_balancer_monitor

import (
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloudflare/tf-migrate/internal/testhelpers"
	"github.com/cloudflare/tf-migrate/internal/transform"
)

func TestV4ToV5Transformation(t *testing.T) {
	migrator := NewV4ToV5Migrator()

	t.Run("ConfigTransformation", func(t *testing.T) {
		tests := []testhelpers.ConfigTestCase{
			{
				Name: "Minimal resource",
				Input: `resource "cloudflare_load_balancer_monitor" "example" {
  account_id = "abc123"
}`,
				Expected: `resource "cloudflare_load_balancer_monitor" "example" {
  account_id = "abc123"
}`,
			},
			{
				Name: "Resource with single header",
				Input: `resource "cloudflare_load_balancer_monitor" "example" {
  account_id = "abc123"

  header {
    header = "Host"
    values = ["cf-tf-test.com"]
  }
}`,
				Expected: `resource "cloudflare_load_balancer_monitor" "example" {
  account_id = "abc123"

  header = {
    "Host" = ["cf-tf-test.com"]
  }
}`,
			},
			{
				Name: "Resource with multiple headers",
				Input: `resource "cloudflare_load_balancer_monitor" "example" {
  account_id = "abc123"

  header {
    header = "Host"
    values = ["cf-tf-test.com"]
  }

  header {
    header = "User-Agent"
    values = ["Mozilla/5.0"]
  }
}`,
				Expected: `resource "cloudflare_load_balancer_monitor" "example" {
  account_id = "abc123"

  header = {
    "Host"       = ["cf-tf-test.com"]
    "User-Agent" = ["Mozilla/5.0"]
  }
}`,
			},
			{
				Name: "Complete resource with all fields",
				Input: `resource "cloudflare_load_balancer_monitor" "example" {
  account_id       = "abc123"
  type             = "https"
  interval         = 60
  retries          = 2
  timeout          = 5
  method           = "GET"
  path             = "/health"
  expected_codes   = "2xx"
  expected_body    = "alive"
  follow_redirects = true
  allow_insecure   = false
  description      = "Test monitor"
  port             = 443

  header {
    header = "Host"
    values = ["cf-tf-test.com"]
  }
}`,
				Expected: `resource "cloudflare_load_balancer_monitor" "example" {
  account_id       = "abc123"
  type             = "https"
  interval         = 60
  retries          = 2
  timeout          = 5
  method           = "GET"
  path             = "/health"
  expected_codes   = "2xx"
  expected_body    = "alive"
  follow_redirects = true
  allow_insecure   = false
  description      = "Test monitor"
  port             = 443

  header = {
    "Host" = ["cf-tf-test.com"]
  }
}`,
			},
		}

		testhelpers.RunConfigTransformTests(t, tests, migrator)
	})

}

func TestDynamicHeaderLeftInPlaceWarns(t *testing.T) {
	const input = `resource "cloudflare_load_balancer_monitor" "m" {
  header {
    header = "Host"
    values = ["example.com"]
  }
  dynamic "header" {
    for_each = var.headers
    content {
      header = header.key
      values = header.value
    }
  }
}
`
	file, diags := hclwrite.ParseConfig([]byte(input), "test.tf", hcl.InitialPos)
	require.False(t, diags.HasErrors())
	ctx := &transform.Context{}
	_, err := NewV4ToV5Migrator().TransformConfig(ctx, file.Body().Blocks()[0])
	require.NoError(t, err)
	require.Len(t, ctx.Diagnostics, 1)
	assert.Equal(t, `dynamic "header" not migrated on cloudflare_load_balancer_monitor.m`, ctx.Diagnostics[0].Summary)
	assert.Equal(t, input, string(file.Bytes()))
}
