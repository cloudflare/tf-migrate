package zero_trust_access_application

import (
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloudflare/tf-migrate/internal/transform"
)

func migrate(t *testing.T, input string) string {
	t.Helper()
	file, diags := hclwrite.ParseConfig([]byte(input), "test.tf", hcl.InitialPos)
	require.False(t, diags.HasErrors())
	ctx := &transform.Context{Filename: "test.tf", CFGFile: file}
	out := hclwrite.NewEmptyFile()
	m := NewV4ToV5Migrator()
	for _, b := range file.Body().Blocks() {
		res, err := m.TransformConfig(ctx, b)
		require.NoError(t, err)
		for _, nb := range res.Blocks {
			out.Body().AppendBlock(nb)
		}
	}
	for _, d := range ctx.Diagnostics {
		assert.Equal(t, transform.DiagInfo, d.Severity, d.Summary)
	}
	return strings.TrimSpace(string(hclwrite.Format(out.Bytes())))
}

func TestV4ToV5(t *testing.T) {
	for _, tt := range []struct{ name, input, expected string }{
		{
			name: "lookup by name",
			input: `data "cloudflare_zero_trust_access_application" "app" {
  account_id = var.account_id
  name       = "My App"
}`,
			expected: `data "cloudflare_zero_trust_access_application" "app" {
  account_id = var.account_id
  filter = {
    exact = true
    name  = "My App"
  }
}`,
		},
		{
			name: "deprecated v4 name, lookup by domain, zone scope",
			input: `data "cloudflare_access_application" "app" {
  zone_id = var.zone_id
  domain  = "app.${var.domain}/path"
}`,
			expected: `data "cloudflare_zero_trust_access_application" "app" {
  zone_id = var.zone_id
  filter = {
    domain = "app.${var.domain}/path"
    exact  = true
  }
}`,
		},
		{
			name: "for_each is kept",
			input: `data "cloudflare_access_application" "apps" {
  for_each   = toset(var.app_names)
  account_id = var.account_id
  name       = each.value
}`,
			expected: `data "cloudflare_zero_trust_access_application" "apps" {
  for_each   = toset(var.app_names)
  account_id = var.account_id
  filter = {
    exact = true
    name  = each.value
  }
}`,
		},
		{
			name: "already v5 with app_id",
			input: `data "cloudflare_zero_trust_access_application" "app" {
  account_id = var.account_id
  app_id     = var.app_id
}`,
			expected: `data "cloudflare_zero_trust_access_application" "app" {
  account_id = var.account_id
  app_id     = var.app_id
}`,
		},
		{
			name: "already v5 with filter",
			input: `data "cloudflare_zero_trust_access_application" "app" {
  account_id = var.account_id
  filter = {
    name = "My App"
  }
}`,
			expected: `data "cloudflare_zero_trust_access_application" "app" {
  account_id = var.account_id
  filter = {
    name = "My App"
  }
}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, migrate(t, tt.input))
		})
	}
}

func TestCanHandleAndRename(t *testing.T) {
	m := NewV4ToV5Migrator()
	assert.True(t, m.CanHandle("data.cloudflare_access_application"))
	assert.True(t, m.CanHandle("data.cloudflare_zero_trust_access_application"))
	assert.False(t, m.CanHandle("cloudflare_access_application"))
	from, to := m.(transform.ResourceRenamer).GetResourceRename()
	assert.Equal(t, []string{"data.cloudflare_access_application", "data.cloudflare_zero_trust_access_application"}, from)
	assert.Equal(t, "data.cloudflare_zero_trust_access_application", to)
}

// v5 fails unless exactly one application matches, so converted lookups get an
// info diagnostic. Lookups by app_id or an existing filter don't.
func TestLookupDiagnostic(t *testing.T) {
	for _, tt := range []struct {
		name, input string
		want        int
	}{
		{"lookup by name", `data "cloudflare_access_application" "app" {
  account_id = var.account_id
  name       = "My App"
}`, 1},
		{"lookup by app_id", `data "cloudflare_zero_trust_access_application" "app" {
  account_id = var.account_id
  app_id     = var.app_id
}`, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file, diags := hclwrite.ParseConfig([]byte(tt.input), "test.tf", hcl.InitialPos)
			require.False(t, diags.HasErrors())
			ctx := &transform.Context{Filename: "test.tf", CFGFile: file}
			_, err := NewV4ToV5Migrator().TransformConfig(ctx, file.Body().Blocks()[0])
			require.NoError(t, err)
			require.Len(t, ctx.Diagnostics, tt.want)
			if tt.want == 1 {
				assert.Equal(t, transform.DiagInfo, ctx.Diagnostics[0].Severity)
				assert.Contains(t, ctx.Diagnostics[0].Summary, "data.cloudflare_zero_trust_access_application.app")
				assert.Contains(t, ctx.Diagnostics[0].Detail, "app_id")
			}
		})
	}
}
