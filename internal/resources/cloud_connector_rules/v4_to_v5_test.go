package cloud_connector_rules

import (
	"testing"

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

  rules = [for value in var.buckets : {
    expression                     = value.expression
    cloud_connector_rules_provider = "aws_s3"
    parameters = {
      host = value.host
    }
  }]
}`,
		},
		{
			Name: "mixed static and dynamic rules are merged with concat",
			Input: `
resource "cloudflare_cloud_connector_rules" "mixed" {
  zone_id = var.zone_id

  rules {
    expression = "http.uri"
    provider   = "aws_s3"
  }

  dynamic "rules" {
    for_each = var.buckets
    content {
      expression = rules.value.expression
      provider   = "aws_s3"
    }
  }
}`,
			Expected: `
resource "cloudflare_cloud_connector_rules" "mixed" {
  zone_id = var.zone_id

  rules = concat([{
    expression                     = "http.uri"
    cloud_connector_rules_provider = "aws_s3"
    }], [for value in var.buckets : {
    expression                     = value.expression
    cloud_connector_rules_provider = "aws_s3"
  }])
}`,
		},
		{
			Name: "mixed rules keep dynamic first when it comes first",
			Input: `
resource "cloudflare_cloud_connector_rules" "mixed" {
  zone_id = var.zone_id

  dynamic "rules" {
    for_each = var.buckets
    content {
      expression = rules.value.expression
      provider   = "aws_s3"
    }
  }

  rules {
    expression = "http.uri"
    provider   = "aws_s3"
  }
}`,
			Expected: `
resource "cloudflare_cloud_connector_rules" "mixed" {
  zone_id = var.zone_id

  rules = concat([for value in var.buckets : {
    expression                     = value.expression
    cloud_connector_rules_provider = "aws_s3"
    }], [{
    expression                     = "http.uri"
    cloud_connector_rules_provider = "aws_s3"
  }])
}`,
		},
	}

	testhelpers.RunConfigTransformTests(t, tests, migrator)
}

func TestInvalidAttributeReferences(t *testing.T) {
	refs := NewV4ToV5Migrator().(transform.InvalidAttributeReferenceDetector).GetInvalidAttributeReferences()
	if len(refs) != 1 || refs[0].Attribute != "rules" || !refs[0].ReviewOnly {
		t.Fatalf("unexpected invalid attribute references: %+v", refs)
	}
}
