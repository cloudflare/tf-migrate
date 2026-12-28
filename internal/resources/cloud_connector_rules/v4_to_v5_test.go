package cloud_connector_rules

import (
	"regexp"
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
			Name: "rules blocks become a list with the renamed provider field",
			Input: `
resource "cloudflare_cloud_connector_rules" "test" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"

  rules {
    enabled     = true
    expression  = "http.request.uri.path wildcard \"/images/*\""
    provider    = "aws_s3"
    description = "images"
    parameters {
      host = "images.s3.us-east-1.amazonaws.com"
    }
  }

  rules {
    expression = "true"
    provider   = "gcp_storage"
    parameters {
      host = "storage.googleapis.com"
    }
  }
}`,
			Expected: `
resource "cloudflare_cloud_connector_rules" "test" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"

  rules = [
    {
      enabled                        = true
      expression                     = "http.request.uri.path wildcard \"/images/*\""
      description                    = "images"
      cloud_connector_rules_provider = "aws_s3"
      parameters = {
        host = "images.s3.us-east-1.amazonaws.com"
      }
    },
    {
      expression                     = "true"
      cloud_connector_rules_provider = "gcp_storage"
      parameters = {
        host = "storage.googleapis.com"
      }
    }
  ]
}`,
		},
	}

	testhelpers.RunConfigTransformTests(t, tests, migrator)
}

// The for-list builder emits spacing inside its tokens, which the shared helper's token comparison
// rejects, so these compare formatted output, ignoring the blank lines that removed blocks leave.
func TestDynamicBlockTransformation(t *testing.T) {
	tests := []testhelpers.ConfigTestCase{
		{
			Name: "dynamic rules become a for expression",
			Input: `
resource "cloudflare_cloud_connector_rules" "dyn" {
  zone_id = var.zone_id

  dynamic "rules" {
    for_each = var.buckets
    content {
      expression = rules.value.expression
      provider   = "aws_s3"
      parameters {
        host = rules.value.host
      }
    }
  }
}`,
			Expected: `
resource "cloudflare_cloud_connector_rules" "dyn" {
  zone_id = var.zone_id

  rules = [for k, v in var.buckets : {
    expression                     = v.expression
    cloud_connector_rules_provider = "aws_s3"
    parameters = {
      host = v.host
    }
  }]
}`,
		},
		{
			Name: "interleaved static and dynamic rules keep source order",
			Input: `
resource "cloudflare_cloud_connector_rules" "mixed" {
  zone_id = var.zone_id

  rules {
    expression = "first"
    provider   = "aws_s3"
  }

  dynamic "rules" {
    for_each = var.buckets
    content {
      expression = rules.value.expression
      provider   = "aws_s3"
    }
  }

  rules {
    expression = "last"
    provider   = "aws_s3"
  }
}`,
			Expected: `
resource "cloudflare_cloud_connector_rules" "mixed" {
  zone_id = var.zone_id

  rules = concat(
    [{
      expression                     = "first"
      cloud_connector_rules_provider = "aws_s3"
    }],
    [for k, v in var.buckets : {
      expression                     = v.expression
      cloud_connector_rules_provider = "aws_s3"
    }],
    [{
      expression                     = "last"
      cloud_connector_rules_provider = "aws_s3"
    }],
  )
}`,
		},
		{
			Name: "iterator key is rewritten, including in templates and with a custom iterator",
			Input: `
resource "cloudflare_cloud_connector_rules" "key" {
  zone_id = var.zone_id

  dynamic "rules" {
    for_each = var.hosts_by_path
    iterator = it
    content {
      expression = "starts_with(http.request.uri.path, \"/${it.key}/\")"
      provider   = "aws_s3"
      parameters {
        host = it.value
      }
    }
  }
}`,
			Expected: `
resource "cloudflare_cloud_connector_rules" "key" {
  zone_id = var.zone_id

  rules = [for k, v in var.hosts_by_path : {
    expression                     = "starts_with(http.request.uri.path, \"/${k}/\")"
    cloud_connector_rules_provider = "aws_s3"
    parameters = {
      host = v
    }
  }]
}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.Name, func(t *testing.T) {
			f, diags := hclwrite.ParseConfig([]byte(tc.Input), "main.tf", hcl.InitialPos)
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			ctx := &transform.Context{FilePath: "main.tf"}
			result, err := NewV4ToV5Migrator().TransformConfig(ctx, f.Body().Blocks()[0])
			if err != nil {
				t.Fatal(err)
			}
			if len(ctx.Diagnostics) != 0 {
				t.Fatalf("unexpected diagnostics: %+v", ctx.Diagnostics)
			}
			out := string(hclwrite.Format(result.Blocks[0].BuildTokens(nil).Bytes()))
			if _, diags := hclwrite.ParseConfig([]byte(out), "out.tf", hcl.InitialPos); diags.HasErrors() {
				t.Fatalf("output doesn't parse: %v\n%s", diags, out)
			}
			if got, want := dropBlankLines(out), dropBlankLines(tc.Expected); got != want {
				t.Fatalf("got:\n%s\n\nwant:\n%s", got, want)
			}
		})
	}
}

func TestInvalidAttributeReferences(t *testing.T) {
	refs := NewV4ToV5Migrator().(transform.InvalidAttributeReferenceDetector).GetInvalidAttributeReferences()
	if len(refs) != 1 || refs[0].Attribute != "rules" || !refs[0].ReviewOnly {
		t.Fatalf("unexpected invalid attribute references: %+v", refs)
	}
}

func TestNestedDynamicBlockIsKeptWithWarning(t *testing.T) {
	src := `resource "cloudflare_cloud_connector_rules" "nested" {
  zone_id = var.zone_id
  rules {
    expression = "true"
    provider   = "aws_s3"
    dynamic "parameters" {
      for_each = var.params
      content {
        host = parameters.value
      }
    }
  }
}`
	f, diags := hclwrite.ParseConfig([]byte(src), "main.tf", hcl.InitialPos)
	if diags.HasErrors() {
		t.Fatal(diags)
	}
	ctx := &transform.Context{FilePath: "main.tf"}
	result, err := NewV4ToV5Migrator().TransformConfig(ctx, f.Body().Blocks()[0])
	if err != nil {
		t.Fatal(err)
	}
	if out := string(result.Blocks[0].BuildTokens(nil).Bytes()); strings.TrimSpace(out) != src {
		t.Fatalf("block changed:\n%s", out)
	}
	if len(ctx.Diagnostics) != 1 || !strings.Contains(ctx.Diagnostics[0].Summary, "rewrite dynamic rules") {
		t.Fatalf("want one warning about dynamic rules, got %+v", ctx.Diagnostics)
	}
}

func dropBlankLines(s string) string {
	return regexp.MustCompile(`\n\s*\n`).ReplaceAllString(strings.TrimSpace(s), "\n")
}
