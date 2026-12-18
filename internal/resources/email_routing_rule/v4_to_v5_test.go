package email_routing_rule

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
				Name: "literal matcher and forward action",
				Input: `resource "cloudflare_email_routing_rule" "example" {
  zone_id  = var.cloudflare_zone_id
  name     = "terraform rule"
  enabled  = true
  priority = 10

  matcher {
    type  = "literal"
    field = "to"
    value = "test@example.com"
  }

  action {
    type  = "forward"
    value = ["destination@example.net"]
  }
}`,
				Expected: `resource "cloudflare_email_routing_rule" "example" {
  zone_id  = var.cloudflare_zone_id
  name     = "terraform rule"
  enabled  = true
  priority = 10

  matchers = [
    {
      type  = "literal"
      field = "to"
      value = "test@example.com"
    }
  ]
  actions = [
    {
      type  = "forward"
      value = ["destination@example.net"]
    }
  ]
}`,
			},
			{
				Name: "all matcher and drop action have no optional fields",
				Input: `resource "cloudflare_email_routing_rule" "example" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  name    = "drop everything"

  matcher {
    type = "all"
  }

  action {
    type = "drop"
  }
}`,
				Expected: `resource "cloudflare_email_routing_rule" "example" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  name    = "drop everything"

  matchers = [
    {
      type = "all"
    }
  ]
  actions = [
    {
      type = "drop"
    }
  ]
}`,
			},
			{
				Name: "multiple blocks keep their order",
				Input: `resource "cloudflare_email_routing_rule" "example" {
  zone_id = var.cloudflare_zone_id
  name    = "two of each"

  matcher {
    type  = "literal"
    field = "to"
    value = "first@example.com"
  }

  matcher {
    type  = "literal"
    field = "to"
    value = "second@example.com"
  }

  action {
    type  = "worker"
    value = [cloudflare_workers_script.inbound.name]
  }

  action {
    type  = "forward"
    value = [var.destination]
  }
}`,
				Expected: `resource "cloudflare_email_routing_rule" "example" {
  zone_id = var.cloudflare_zone_id
  name    = "two of each"

  matchers = [
    {
      type  = "literal"
      field = "to"
      value = "first@example.com"
    },
    {
      type  = "literal"
      field = "to"
      value = "second@example.com"
    }
  ]
  actions = [
    {
      type  = "worker"
      value = [cloudflare_workers_script.inbound.name]
    },
    {
      type  = "forward"
      value = [var.destination]
    }
  ]
}`,
			},
			{
				Name: "meta-arguments and lifecycle references",
				Input: `resource "cloudflare_email_routing_rule" "example" {
  for_each = var.forwards
  zone_id  = var.cloudflare_zone_id
  name     = "forward ${each.key}"

  matcher {
    type  = "literal"
    field = "to"
    value = each.key
  }

  action {
    type  = "forward"
    value = [each.value]
  }

  lifecycle {
    ignore_changes = [action]
  }
}`,
				Expected: `resource "cloudflare_email_routing_rule" "example" {
  for_each = var.forwards
  zone_id  = var.cloudflare_zone_id
  name     = "forward ${each.key}"

  lifecycle {
    ignore_changes = [actions]
  }
  matchers = [
    {
      type  = "literal"
      field = "to"
      value = each.key
    }
  ]
  actions = [
    {
      type  = "forward"
      value = [each.value]
    }
  ]
}`,
			},
			{
				Name: "catch-all rule",
				Input: `resource "cloudflare_email_routing_catch_all" "example" {
  zone_id = var.cloudflare_zone_id
  name    = "catch all"
  enabled = true

  matcher {
    type = "all"
  }

  action {
    type  = "forward"
    value = ["destination@example.net"]
  }
}`,
				Expected: `resource "cloudflare_email_routing_catch_all" "example" {
  zone_id = var.cloudflare_zone_id
  name    = "catch all"
  enabled = true

  matchers = [
    {
      type = "all"
    }
  ]
  actions = [
    {
      type  = "forward"
      value = ["destination@example.net"]
    }
  ]
}`,
			},
		}

		testhelpers.RunConfigTransformTests(t, tests, migrator)
	})

	// ConvertDynamicBlockToForList emits spacing inside its tokens, which the
	// semantic comparison of RunConfigTransformTests doesn't normalise, so
	// this compares the formatted output.
	t.Run("DynamicBlocks", func(t *testing.T) {
		input := `resource "cloudflare_email_routing_rule" "example" {
  zone_id = var.cloudflare_zone_id
  name    = "dynamic"
  dynamic "matcher" {
    for_each = var.matchers
    content {
      type  = matcher.value.type
      field = matcher.value.field
      value = matcher.value.value
    }
  }
  dynamic "action" {
    for_each = var.destinations
    iterator = dest
    content {
      type  = "forward"
      value = [dest.value]
    }
  }
}
`
		expected := `resource "cloudflare_email_routing_rule" "example" {
  zone_id = var.cloudflare_zone_id
  name    = "dynamic"
  matchers = [for k, v in var.matchers : {
    type  = v.type
    field = v.field
    value = v.value
  }]
  actions = [for k, v in var.destinations : {
    type  = "forward"
    value = [v]
  }]
}
`
		file, diags := hclwrite.ParseConfig([]byte(input), "test.tf", hcl.InitialPos)
		require.False(t, diags.HasErrors())
		ctx := &transform.Context{Filename: "test.tf", CFGFile: file}
		_, err := migrator.TransformConfig(ctx, file.Body().Blocks()[0])
		require.NoError(t, err)
		assert.Empty(t, ctx.Diagnostics)
		assert.Equal(t, string(hclwrite.Format([]byte(expected))), string(hclwrite.Format(file.Bytes())))
	})

	t.Run("UnconvertedDynamicBlockWarns", func(t *testing.T) {
		tests := []struct {
			name    string
			actions string
			kept    string
			reason  string
		}{
			{
				name: "mixed with a static block",
				actions: `  action {
    type = "drop"
  }
  dynamic "action" {
    for_each = var.destinations
    content {
      type  = "forward"
      value = [action.value]
    }
  }`,
				kept:   "action {",
				reason: `static "action" blocks, which were left in place too`,
			},
			{
				name: "second dynamic block",
				actions: `  dynamic "action" {
    for_each = var.workers
    content {
      type  = "worker"
      value = [action.value]
    }
  }
  dynamic "action" {
    for_each = var.destinations
    content {
      type  = "forward"
      value = [action.value]
    }
  }`,
				kept:   "var.destinations",
				reason: `more than one dynamic "action" block`,
			},
			{
				name: "no content block",
				actions: `  dynamic "action" {
    for_each = var.destinations
  }`,
				kept:   "var.destinations",
				reason: "the dynamic block has no content block",
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				input := `resource "cloudflare_email_routing_rule" "example" {
  zone_id = var.cloudflare_zone_id
  name    = "mixed"

  matcher {
    type = "all"
  }

` + tt.actions + `
}
`
				file, diags := hclwrite.ParseConfig([]byte(input), "test.tf", hcl.InitialPos)
				require.False(t, diags.HasErrors())
				ctx := &transform.Context{Filename: "test.tf", CFGFile: file}
				_, err := migrator.TransformConfig(ctx, file.Body().Blocks()[0])
				require.NoError(t, err)

				require.Len(t, ctx.Diagnostics, 1)
				assert.Equal(t, hcl.DiagWarning, ctx.Diagnostics[0].Severity)
				assert.Contains(t, ctx.Diagnostics[0].Summary, "cloudflare_email_routing_rule.example")
				assert.Contains(t, ctx.Diagnostics[0].Detail, `"action"`)
				assert.Contains(t, ctx.Diagnostics[0].Detail, tt.reason)

				output := string(file.Bytes())
				assert.Contains(t, output, "matchers = [")
				assert.Contains(t, output, `dynamic "action" {`)
				assert.Contains(t, output, tt.kept)
			})
		}
	})
}
