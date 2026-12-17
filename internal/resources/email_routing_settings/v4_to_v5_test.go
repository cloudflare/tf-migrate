package email_routing_settings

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
				Name: "enabled is removed",
				Input: `resource "cloudflare_email_routing_settings" "example" {
  zone_id = var.cloudflare_zone_id
  enabled = true
}`,
				Expected: `resource "cloudflare_email_routing_settings" "example" {
  zone_id = var.cloudflare_zone_id
}`,
			},
			{
				Name: "skip_wizard is removed",
				Input: `resource "cloudflare_email_routing_settings" "example" {
  zone_id     = "0da42c8d2132a9ddaf714f9e7c920711"
  enabled     = true
  skip_wizard = true
}`,
				Expected: `resource "cloudflare_email_routing_settings" "example" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
}`,
			},
			{
				Name: "meta-arguments are kept",
				Input: `resource "cloudflare_email_routing_settings" "example" {
  for_each = toset(var.zone_ids)
  zone_id  = each.value
  enabled  = true

  lifecycle {
    prevent_destroy = true
  }
}`,
				Expected: `resource "cloudflare_email_routing_settings" "example" {
  for_each = toset(var.zone_ids)
  zone_id  = each.value

  lifecycle {
    prevent_destroy = true
  }
}`,
			},
		}

		testhelpers.RunConfigTransformTests(t, tests, migrator)
	})

	t.Run("EnabledWarning", func(t *testing.T) {
		tests := []struct {
			name    string
			enabled string
			warns   bool
		}{
			{"literal true", "true", false},
			{"literal false", "false", true},
			{"expression", "var.email_routing_enabled", true},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				input := `resource "cloudflare_email_routing_settings" "example" {
  zone_id = var.cloudflare_zone_id
  enabled = ` + tt.enabled + `
}
`
				file, diags := hclwrite.ParseConfig([]byte(input), "test.tf", hcl.InitialPos)
				require.False(t, diags.HasErrors())
				ctx := &transform.Context{Filename: "test.tf", CFGFile: file}
				_, err := migrator.TransformConfig(ctx, file.Body().Blocks()[0])
				require.NoError(t, err)

				assert.NotContains(t, string(file.Bytes()), "enabled")
				if !tt.warns {
					assert.Empty(t, ctx.Diagnostics)
					return
				}
				require.Len(t, ctx.Diagnostics, 1)
				assert.Equal(t, hcl.DiagWarning, ctx.Diagnostics[0].Severity)
				assert.Contains(t, ctx.Diagnostics[0].Summary, "cloudflare_email_routing_settings.example")
				assert.Contains(t, ctx.Diagnostics[0].Detail, "enabled = "+tt.enabled)
			})
		}
	})
}
