package zero_trust_access_group

import (
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloudflare/tf-migrate/internal/transform"
)

// migrateForExprGroup migrates one v4 group and returns the formatted
// output and the diagnostics.
func migrateForExprGroup(t *testing.T, input string) (string, hcl.Diagnostics) {
	t.Helper()
	file, diags := hclwrite.ParseConfig([]byte(input), "test.tf", hcl.InitialPos)
	require.False(t, diags.HasErrors(), "parse input: %v", diags)

	ctx := &transform.Context{Content: []byte(input), Filename: "test.tf", CFGFile: file}
	block := file.Body().Blocks()[0]
	_, err := NewV4ToV5Migrator().TransformConfig(ctx, block)
	require.NoError(t, err)

	return string(hclwrite.Format(file.Bytes())), ctx.Diagnostics
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// A filtered for expression in a selector keeps its variables and its if
// clause exactly as written. Dropping the clause would grant access to every
// element of the collection.
func TestForExpressionFiltersAreKept(t *testing.T) {
	tests := []struct {
		name  string
		block string
		want  string
		// cond is the if clause, which must be copied byte for byte.
		cond string
	}{
		{
			name:  "one variable, function call condition",
			block: `include { email = [for e in var.emails : e if endswith(e, "@example.com")] }`,
			want:  `include = [for e in var.emails : { email = { email = e } } if endswith(e, "@example.com")]`,
			cond:  `endswith(e, "@example.com")`,
		},
		{
			name:  "key and value variables",
			block: `include { email = [for email, expires in local.temporary_emails : email if timecmp(expires, plantimestamp()) > 0] }`,
			want:  `include = [for email, expires in local.temporary_emails : { email = { email = email } } if timecmp(expires, plantimestamp()) > 0]`,
			cond:  `timecmp(expires, plantimestamp()) > 0`,
		},
		{
			name:  "attribute value and attribute condition",
			block: `include { email = [for u in var.users : u.email if u.active] }`,
			want:  `include = [for u in var.users : { email = { email = u.email } } if u.active]`,
			cond:  `u.active`,
		},
		{
			name:  "key variable as the value",
			block: `include { email = [for k, v in var.emails : k if v] }`,
			want:  `include = [for k, v in var.emails : { email = { email = k } } if v]`,
			cond:  `v`,
		},
		{
			name:  "negated call with expanded arguments",
			block: `include { email = [for u in var.users : u.email if !contains(concat(var.blocked_lists...), u.email)] }`,
			want:  `include = [for u in var.users : { email = { email = u.email } } if !contains(concat(var.blocked_lists...), u.email)]`,
			cond:  `!contains(concat(var.blocked_lists...), u.email)`,
		},
		{
			name:  "index into a call result",
			block: `include { email = [for e in var.emails : e if split("@", e)[1] == "example.com"] }`,
			want:  `include = [for e in var.emails : { email = { email = e } } if split("@", e)[1] == "example.com"]`,
			cond:  `split("@", e)[1] == "example.com"`,
		},
		{
			name:  "escaped regex",
			block: `include { email = [for e in var.emails : e if can(regex("@example\\.com$", e))] }`,
			want:  `include = [for e in var.emails : { email = { email = e } } if can(regex("@example\\.com$", e))]`,
			cond:  `can(regex("@example\\.com$", e))`,
		},
		{
			name:  "IP in the condition is not normalized",
			block: `require { ip = [for i in var.ips : i if i != "10.0.0.1"] }`,
			want:  `require = [for i in var.ips : { ip = { ip = i } } if i != "10.0.0.1"]`,
			cond:  `i != "10.0.0.1"`,
		},
		{
			name:  "other selector type",
			block: `include { group = [for g in var.groups : g.id if g.enabled] }`,
			want:  `include = [for g in var.groups : { group = { id = g.id } } if g.enabled]`,
			cond:  `g.enabled`,
		},
		{
			name:  "filtered for next to another selector",
			block: "include {\n    email = [for u in var.users : u.email if u.active]\n    geo   = [\"US\"]\n  }",
			want:  `include = concat([for u in var.users : { email = { email = u.email } } if u.active], [ { geo = { country_code = "US" } }, ])`,
			cond:  `u.active`,
		},
		{
			name:  "splat in the condition",
			block: `include { email = [for u in var.users : u.email if !contains(var.blocked[*].email, u.email)] }`,
			want:  `include = [for u in var.users : { email = { email = u.email } } if !contains(var.blocked[*].email, u.email)]`,
			cond:  `!contains(var.blocked[*].email, u.email)`,
		},
		{
			name:  "legacy attribute splat and index in the condition",
			block: `include { email = [for u in var.users : u.email if u.email != var.admins.*.email[0]] }`,
			want:  `include = [for u in var.users : { email = { email = u.email } } if u.email != var.admins.*.email[0]]`,
			cond:  `u.email != var.admins.*.email[0]`,
		},
		{
			name:  "null and unary minus in the condition",
			block: `include { email = [for u in var.users : u.email if u.email != null && u.level > -var.min_level] }`,
			want:  `include = [for u in var.users : { email = { email = u.email } } if u.email != null && u.level > -var.min_level]`,
			cond:  `u.email != null && u.level > -var.min_level`,
		},
		{
			// hclwrite formats "if (" as "if(", as it does for every file
			// tf-migrate writes; the expression itself is unchanged.
			name:  "parenthesized conditional in the condition",
			block: `include { email = [for u in var.users : u.email if (u.admin ? u.active : u.verified)] }`,
			want:  `include = [for u in var.users : { email = { email = u.email } } if(u.admin ? u.active : u.verified)]`,
		},
		{
			name:  "unfiltered for keeps its key variable",
			block: `include { email = [for k, v in var.emails : v] }`,
			want:  `include = [for k, v in var.emails : { email = { email = v } }]`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := "resource \"cloudflare_access_group\" \"test\" {\n  account_id = \"abc123\"\n  name       = \"Test\"\n  " + tt.block + "\n}\n"
			out, diags := migrateForExprGroup(t, input)
			assert.Contains(t, collapseSpace(out), tt.want)
			if tt.cond != "" {
				assert.Contains(t, out, " if "+tt.cond+"]")
			}
			assert.Empty(t, diags)
			assert.NotContains(t, out, "MIGRATION WARNING")
		})
	}
}

// IP normalization still applies outside the for expression.
func TestForExpressionIPNormalizationOutsideFor(t *testing.T) {
	out, _ := migrateForExprGroup(t, `resource "cloudflare_access_group" "test" {
  account_id = "abc123"
  name       = "Test"
  include {
    ip = [for i in var.ips : i if i != "10.0.0.1"]
  }
  include {
    ip = ["10.0.0.2"]
  }
}
`)
	assert.Contains(t, collapseSpace(out), `[for i in var.ips : { ip = { ip = i } } if i != "10.0.0.1"]`)
	assert.Contains(t, out, ` if i != "10.0.0.1"]`)
	assert.Contains(t, collapseSpace(out), `{ ip = { ip = "10.0.0.2/32" } }`)
	assert.NotContains(t, out, `"10.0.0.1/32"`)
}

// A for expression that cannot be rewritten as a list of selector objects is
// left as written, with a warning, rather than migrated to something else.
func TestForExpressionUnsupportedIsLeftWithWarning(t *testing.T) {
	out, diags := migrateForExprGroup(t, `resource "cloudflare_access_group" "test" {
  account_id = "abc123"
  name       = "Test"
  include {
    email = { for k, v in var.emails : k => v if v != "" }
  }
  exclude {
    email = ["blocked@example.com"]
  }
}
`)
	assert.Contains(t, out, `email = { for k, v in var.emails : k => v if v != "" }`)
	assert.Contains(t, out, "# MIGRATION WARNING:")
	// Other attributes are still migrated.
	assert.Contains(t, collapseSpace(out), `exclude = [ { email = { email = "blocked@example.com" } }, ]`)

	require.Len(t, diags, 1)
	assert.Equal(t, hcl.DiagWarning, diags[0].Severity)
	assert.True(t, strings.Contains(diags[0].Summary, "include"), diags[0].Summary)
}

// A filtered for expression next to a selector value the group migrator
// doesn't convert leaves the whole rule as written, with a warning.
func TestForExpressionNextToUnconvertedValueIsLeftWithWarning(t *testing.T) {
	out, diags := migrateForExprGroup(t, `resource "cloudflare_access_group" "test" {
  account_id = "abc123"
  name       = "Test"
  include {
    email        = [for u in var.users : u.email if u.active]
    email_domain = concat(var.domains, ["example.com"])
  }
}
`)
	assert.Contains(t, out, `email        = [for u in var.users : u.email if u.active]`)
	assert.Contains(t, out, "# MIGRATION WARNING:")
	require.Len(t, diags, 1)
	assert.Equal(t, hcl.DiagWarning, diags[0].Severity)
}
