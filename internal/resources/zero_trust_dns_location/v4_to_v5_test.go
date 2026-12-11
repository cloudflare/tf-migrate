package zero_trust_dns_location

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
			Name: "legacy name with networks blocks and endpoints",
			Input: `
resource "cloudflare_teams_location" "legacy" {
  account_id = "f037e56e89293a057740de681ac9abbe"
  name       = "office"

  networks {
    network = "192.0.2.0/24"
  }

  endpoints {
    ipv4 {
      enabled = true
    }
    ipv6 {
      enabled = true
      networks {
        network = "2001:db8::/48"
      }
    }
    doh {
      enabled = true
    }
    dot {
      enabled = false
    }
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_dns_location" "legacy" {
  account_id = "f037e56e89293a057740de681ac9abbe"
  name       = "office"

  networks = [
    {
      network = "192.0.2.0/24"
    }
  ]
  endpoints = {
    ipv4 = {
      enabled = true
    }
    ipv6 = {
      enabled = true
      networks = [
        {
          network = "2001:db8::/48"
        }
      ]
    }
    doh = {
      enabled = true
    }
    dot = {
      enabled = false
    }
  }
}
moved {
  from = cloudflare_teams_location.legacy
  to   = cloudflare_zero_trust_dns_location.legacy
}`,
		},
		{
			Name: "networks attribute form is kept",
			Input: `
resource "cloudflare_zero_trust_dns_location" "attr" {
  account_id = "f037e56e89293a057740de681ac9abbe"
  name       = "office"
  networks   = [{ network = "192.0.2.0/24" }]
}`,
			Expected: `
resource "cloudflare_zero_trust_dns_location" "attr" {
  account_id = "f037e56e89293a057740de681ac9abbe"
  name       = "office"
  networks   = [{ network = "192.0.2.0/24" }]
}`,
		},
		{
			Name: "dynamic networks become a for expression",
			Input: `
resource "cloudflare_zero_trust_dns_location" "dyn" {
  account_id = var.account_id
  name       = "office"

  dynamic "networks" {
    for_each = var.cidrs
    content {
      network = networks.value
    }
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_dns_location" "dyn" {
  account_id = var.account_id
  name       = "office"

  networks = [for value in var.cidrs : {
    network = value
  }]
}`,
		},
		{
			Name: "attributes v5 only computes are removed",
			Input: `
resource "cloudflare_zero_trust_dns_location" "computed" {
  account_id                    = var.account_id
  name                          = "office"
  dns_destination_ips_id        = "0e4a32c6-6fb8-4858-9296-98f51631e8e6"
  dns_destination_ipv6_block_id = "b08f7231-d458-495c-98ef-190604c9ee83"
  anonymized_logs_enabled       = false
}`,
			Expected: `
resource "cloudflare_zero_trust_dns_location" "computed" {
  account_id             = var.account_id
  name                   = "office"
  dns_destination_ips_id = "0e4a32c6-6fb8-4858-9296-98f51631e8e6"
}`,
		},
		{
			Name: "require_token is kept and authentication_enabled is dropped",
			Input: `
resource "cloudflare_zero_trust_dns_location" "token" {
  account_id = var.account_id
  name       = "office"
  endpoints {
    ipv4 {
      enabled = true
    }
    ipv6 {
      enabled = true
    }
    doh {
      enabled                = true
      require_token          = true
      authentication_enabled = true
    }
    dot {
      enabled = true
    }
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_dns_location" "token" {
  account_id = var.account_id
  name       = "office"
  endpoints = {
    ipv4 = {
      enabled = true
    }
    ipv6 = {
      enabled = true
    }
    doh = {
      enabled       = true
      require_token = true
    }
    dot = {
      enabled = true
    }
  }
}`,
		},
	}

	testhelpers.RunConfigTransformTests(t, tests, migrator)
}

func TestMissingEndpointWarning(t *testing.T) {
	src := `
resource "cloudflare_zero_trust_dns_location" "partial" {
  account_id = "f037e56e89293a057740de681ac9abbe"
  name       = "office"
  endpoints {
    ipv4 {
      enabled = true
    }
  }
}`
	file, diags := hclwrite.ParseConfig([]byte(src), "main.tf", hcl.InitialPos)
	if diags.HasErrors() {
		t.Fatal(diags)
	}
	ctx := &transform.Context{}
	if _, err := NewV4ToV5Migrator().TransformConfig(ctx, file.Body().Blocks()[0]); err != nil {
		t.Fatal(err)
	}
	if len(ctx.Diagnostics) != 1 || ctx.Diagnostics[0].Severity != hcl.DiagWarning ||
		!strings.Contains(ctx.Diagnostics[0].Detail, "[ipv6 doh dot]") {
		t.Fatalf("expected one warning naming ipv6, doh, and dot; got %+v", ctx.Diagnostics)
	}
}
