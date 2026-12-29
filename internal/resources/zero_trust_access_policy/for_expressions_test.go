package zero_trust_access_policy

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloudflare/tf-migrate/internal/transform"
)

// migrateIncludes runs the migrator over one v4 policy and returns the
// formatted output and diagnostics.
func migrateIncludes(t *testing.T, input string) (string, hcl.Diagnostics) {
	t.Helper()
	file, diags := hclwrite.ParseConfig([]byte(input), "test.tf", hcl.InitialPos)
	require.False(t, diags.HasErrors(), "parse input: %v", diags)
	ctx := &transform.Context{Content: []byte(input), Filename: "test.tf", CFGFile: file}
	block := file.Body().Blocks()[0]
	_, err := NewV4ToV5Migrator().TransformConfig(ctx, block)
	require.NoError(t, err)
	return string(hclwrite.Format(file.Bytes())), ctx.Diagnostics
}

// A filtered for expression must keep its variables and its if clause byte
// for byte. Dropping the if clause widens who the rule matches.
func TestConfigTransformation_FilteredForExpressions(t *testing.T) {
	tests := []struct {
		name     string
		selector string
		value    string
		want     string
	}{
		{
			name:     "function call in the if clause",
			selector: "email",
			value:    `[for e in var.emails : e if endswith(e, "@example.com")]`,
			want:     `[for v in [for e in var.emails : e if endswith(e, "@example.com")] : { email = { email = v } }]`,
		},
		{
			name:     "key and value variables",
			selector: "email",
			value:    `[for email, expires in local.temporary_emails : email if timecmp(expires, plantimestamp()) > 0]`,
			want:     `[for v in [for email, expires in local.temporary_emails : email if timecmp(expires, plantimestamp()) > 0] : { email = { email = v } }]`,
		},
		{
			name:     "attribute of the value in the if clause",
			selector: "email",
			value:    `[for u in var.users : u.email if u.active]`,
			want:     `[for v in [for u in var.users : u.email if u.active] : { email = { email = v } }]`,
		},
		{
			name:     "key as the value and the value as the if clause",
			selector: "email",
			value:    `[for k, v in var.email_flags : k if v]`,
			want:     `[for v in [for k, v in var.email_flags : k if v] : { email = { email = v } }]`,
		},
		{
			name:     "expanded function argument in the if clause",
			selector: "email",
			value:    `[for u in var.users : u.email if !contains(concat(var.blocked_lists...), u.email)]`,
			want:     `[for v in [for u in var.users : u.email if !contains(concat(var.blocked_lists...), u.email)] : { email = { email = v } }]`,
		},
		{
			name:     "IP address in the if clause is not normalized",
			selector: "ip",
			value:    `[for i in var.ips : i if i != "10.0.0.1"]`,
			want:     `[for v in [for i in var.ips : i if i != "10.0.0.1"] : { ip = { ip = v } }]`,
		},
		{
			name:     "numeric index in the if clause",
			selector: "email",
			value:    `[for e in var.emails : e if split("@", e)[1] == "example.com"]`,
			want:     `[for v in [for e in var.emails : e if split("@", e)[1] == "example.com"] : { email = { email = v } }]`,
		},
		{
			name:     "escaped string in the if clause",
			selector: "email",
			value:    `[for e in var.emails : e if can(regex("@example\\.com$", e))]`,
			want:     `[for v in [for e in var.emails : e if can(regex("@example\\.com$", e))] : { email = { email = v } }]`,
		},
		{
			name:     "for expression without an if clause",
			selector: "email",
			value:    `[for e in var.emails : e]`,
			want:     `[for v in [for e in var.emails : e] : { email = { email = v } }]`,
		},
		{
			name:     "IP addresses in an unfiltered for expression get /32 as before",
			selector: "ip",
			value:    `[for i in ["10.0.0.1", "10.0.0.0/24"] : i]`,
			want:     `[for v in [for i in ["10.0.0.1/32", "10.0.0.0/24"] : i] : { ip = { ip = v } }]`,
		},
		{
			name:     "IP addresses in a filtered for expression are left as written",
			selector: "ip",
			value:    `[for i in ["10.0.0.1", "10.0.0.2"] : i if i != "10.0.0.1"]`,
			want:     `[for v in [for i in ["10.0.0.1", "10.0.0.2"] : i if i != "10.0.0.1"] : { ip = { ip = v } }]`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, attr := range []string{"include", "exclude", "require"} {
				input := fmt.Sprintf(`resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  %s {
    %s = %s
  }
}
`, attr, tt.selector, tt.value)
				out, diags := migrateIncludes(t, input)
				assert.Contains(t, out, attr+" = "+tt.want, "%s:\n%s", attr, out)
				assert.Empty(t, diags)
			}
		})
	}
}

func TestConfigTransformation_FilteredForExpressionWithOtherSelectors(t *testing.T) {
	out, diags := migrateIncludes(t, `resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for u in var.users : u.email if u.active]
    geo   = ["US"]
  }
}
`)
	assert.Contains(t, out, `include = concat([for v in [for u in var.users : u.email if u.active] : { email = { email = v } }], [{ geo = { country_code = "US" } }])`, out)
	assert.Empty(t, diags)
}

// An expression the migrator can't print must not be written as null.
// The attribute is left as written, with a warning.
func TestConfigTransformation_UnprintableConditionLeftAsWritten(t *testing.T) {
	out, diags := migrateIncludes(t, `resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = var.users[*].email
  }
}
`)
	assert.NotContains(t, out, "null", out)
	assert.Contains(t, out, "email = var.users[*].email", out)
	assert.Contains(t, out, "# MIGRATION WARNING: include was not migrated", out)
	require.Len(t, diags, 1)
	assert.Equal(t, hcl.DiagWarning, diags[0].Severity)
	assert.True(t, strings.Contains(diags[0].Summary, "include not migrated on cloudflare_zero_trust_access_policy.test"), diags[0].Summary)
}
