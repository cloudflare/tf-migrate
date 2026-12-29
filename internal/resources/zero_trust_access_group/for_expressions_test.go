package zero_trust_access_group

import (
	"fmt"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloudflare/tf-migrate/internal/transform"
)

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
			want: `[for e in var.emails : {
    email = {
      email = e
    }
  } if endswith(e, "@example.com")]`,
		},
		{
			name:     "key and value variables",
			selector: "email",
			value:    `[for email, expires in local.temporary_emails : email if timecmp(expires, plantimestamp()) > 0]`,
			want: `[for email, expires in local.temporary_emails : {
    email = {
      email = email
    }
  } if timecmp(expires, plantimestamp()) > 0]`,
		},
		{
			name:     "attribute of the value in the if clause",
			selector: "email",
			value:    `[for u in var.users : u.email if u.active]`,
			want: `[for u in var.users : {
    email = {
      email = u.email
    }
  } if u.active]`,
		},
		{
			name:     "key as the value and the value as the if clause",
			selector: "email",
			value:    `[for k, v in var.email_flags : k if v]`,
			want: `[for k, v in var.email_flags : {
    email = {
      email = k
    }
  } if v]`,
		},
		{
			name:     "expanded function argument in the if clause",
			selector: "email",
			value:    `[for u in var.users : u.email if !contains(concat(var.blocked_lists...), u.email)]`,
			want: `[for u in var.users : {
    email = {
      email = u.email
    }
  } if !contains(concat(var.blocked_lists...), u.email)]`,
		},
		{
			name:     "IP address in the if clause is not normalized",
			selector: "ip",
			value:    `[for i in var.ips : i if i != "10.0.0.1"]`,
			want: `[for i in var.ips : {
    ip = {
      ip = i
    }
  } if i != "10.0.0.1"]`,
		},
		{
			name:     "numeric index in the if clause",
			selector: "email",
			value:    `[for e in var.emails : e if split("@", e)[1] == "example.com"]`,
			want: `[for e in var.emails : {
    email = {
      email = e
    }
  } if split("@", e)[1] == "example.com"]`,
		},
		{
			name:     "escaped string in the if clause",
			selector: "email",
			value:    `[for e in var.emails : e if can(regex("@example\\.com$", e))]`,
			want: `[for e in var.emails : {
    email = {
      email = e
    }
  } if can(regex("@example\\.com$", e))]`,
		},
		{
			name:     "IP addresses in an unfiltered for expression get /32 as before",
			selector: "ip",
			value:    `[for i in ["10.0.0.1", "10.0.0.0/24"] : i]`,
			want: `[for i in ["10.0.0.1/32", "10.0.0.0/24"] : {
    ip = {
      ip = i
    }
  }]`,
		},
		{
			name:     "IP addresses in a filtered for expression are left as written",
			selector: "ip",
			value:    `[for i in ["10.0.0.1", "10.0.0.2"] : i if i != "10.0.0.1"]`,
			want: `[for i in ["10.0.0.1", "10.0.0.2"] : {
    ip = {
      ip = i
    }
  } if i != "10.0.0.1"]`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, attr := range []string{"include", "exclude", "require"} {
				input := fmt.Sprintf(`resource "cloudflare_access_group" "test" {
  account_id = "account-123"
  name       = "Test Group"

  %s {
    %s = %s
  }
}
`, attr, tt.selector, tt.value)
				file, diags := hclwrite.ParseConfig([]byte(input), "test.tf", hcl.InitialPos)
				require.False(t, diags.HasErrors(), "parse input: %v", diags)
				ctx := &transform.Context{Content: []byte(input), Filename: "test.tf", CFGFile: file}
				_, err := NewV4ToV5Migrator().TransformConfig(ctx, file.Body().Blocks()[0])
				require.NoError(t, err)
				out := string(hclwrite.Format(file.Bytes()))
				assert.Contains(t, out, attr+" = "+tt.want, "%s:\n%s", attr, out)
				assert.Empty(t, ctx.Diagnostics)
			}
		})
	}
}
