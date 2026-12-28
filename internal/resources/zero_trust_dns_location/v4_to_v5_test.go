package zero_trust_dns_location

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

// The for-list builder emits spacing inside its tokens, which the shared helper's token comparison
// rejects, so these compare formatted output, ignoring the blank lines that removed blocks leave.
func TestDynamicBlockTransformation(t *testing.T) {
	tests := []testhelpers.ConfigTestCase{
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

  networks = [for k, v in var.cidrs : {
    network = v
  }]
}`,
		},
		{
			Name: "mixed static and dynamic networks are all kept",
			Input: `
resource "cloudflare_zero_trust_dns_location" "mixed" {
  account_id = var.account_id
  name       = "office"

  networks {
    network = "192.0.2.0/24"
  }

  dynamic "networks" {
    for_each = var.cidrs
    content {
      network = networks.value
    }
  }

  dynamic "networks" {
    for_each = var.by_cidr
    iterator = net
    content {
      network = net.key
    }
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_dns_location" "mixed" {
  account_id = var.account_id
  name       = "office"

  networks = concat(
    concat(
      [for k, v in var.cidrs : {
        network = v
      }],
      [for k, v in var.by_cidr : {
        network = k
      }],
    ),
    [{
      network = "192.0.2.0/24"
    }],
  )
}`,
		},
		{
			Name: "dynamic networks inside an endpoint",
			Input: `
resource "cloudflare_zero_trust_dns_location" "ep" {
  account_id = var.account_id
  name       = "office"
  endpoints {
    ipv4 {
      enabled = true
    }
    ipv6 {
      enabled = true
      dynamic "networks" {
        for_each = var.cidrs
        content {
          network = networks.value
        }
      }
    }
    doh {
      enabled = true
    }
    dot {
      enabled = true
    }
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_dns_location" "ep" {
  account_id = var.account_id
  name       = "office"
  endpoints = {
    ipv4 = {
      enabled = true
    }
    ipv6 = {
      enabled = true
      networks = [for k, v in var.cidrs : {
        network = v
      }]
    }
    doh = {
      enabled = true
    }
    dot = {
      enabled = true
    }
  }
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

// Dynamic endpoints can't be converted. Dropping them would lose require_token, so they stay as
// written and the warning says so.
func TestDynamicEndpointsAreKeptWithWarning(t *testing.T) {
	cases := map[string]string{
		"dynamic endpoints": `dynamic "endpoints" {
    for_each = var.endpoints
    content {
      doh {
        require_token = true
      }
    }
  }`,
		"dynamic endpoint type": `endpoints {
    ipv4 {
      enabled = true
    }
    dynamic "doh" {
      for_each = var.doh
      content {
        require_token = true
      }
    }
  }`,
	}
	for name, blocks := range cases {
		t.Run(name, func(t *testing.T) {
			src := `resource "cloudflare_zero_trust_dns_location" "dyn" {
  account_id = var.account_id
  name       = "office"
  ` + blocks + `
}`
			file, diags := hclwrite.ParseConfig([]byte(src), "main.tf", hcl.InitialPos)
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			ctx := &transform.Context{FilePath: "main.tf"}
			result, err := NewV4ToV5Migrator().TransformConfig(ctx, file.Body().Blocks()[0])
			if err != nil {
				t.Fatal(err)
			}
			if out := string(result.Blocks[0].BuildTokens(nil).Bytes()); !strings.Contains(out, blocks) {
				t.Fatalf("dynamic block changed or dropped:\n%s", out)
			}
			if len(ctx.Diagnostics) != 1 || !strings.Contains(ctx.Diagnostics[0].Summary, "rewrite dynamic blocks") {
				t.Fatalf("want one warning about dynamic blocks, got %+v", ctx.Diagnostics)
			}
		})
	}
}

func dropBlankLines(s string) string {
	return regexp.MustCompile(`\n\s*\n`).ReplaceAllString(strings.TrimSpace(s), "\n")
}
