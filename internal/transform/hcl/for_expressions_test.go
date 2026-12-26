package hcl

import (
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKeepForExprSourceAndForExprTokens(t *testing.T) {
	tests := []string{
		`[for e in var.emails : e if endswith(e, "@example.com")]`,
		`[for k, v in var.m : k if v]`,
		`[for u in var.users : lower(u.email) if (u.active && !u.locked) || u.admin]`,
		`[for e in var.emails : e if can(regex("@example\\.com$", e))]`,
		`{ for k, v in var.m : k => v if v != "" }`,
		`{ for u in var.users : u.team => u.email... }`,
		`[for i in var.ips : i if i != "10.0.0.1"]`,
	}
	for _, src := range tests {
		t.Run(src, func(t *testing.T) {
			expr, diags := hclsyntax.ParseExpression([]byte(src), "", hcl.InitialPos)
			require.False(t, diags.HasErrors(), diags.Error())
			forExpr := expr.(*hclsyntax.ForExpr)

			require.True(t, KeepForExprSource(expr, []byte(src)))
			tokens := ForExprTokens(forExpr, func(e hclsyntax.Expression) hclwrite.Tokens {
				return e.(*SourceExpr).Tokens()
			})
			// Output is formatted, so compare with the formatted source.
			assert.Equal(t, string(hclwrite.Format([]byte(src))), string(hclwrite.Format(tokens.Bytes())))
		})
	}
}

func TestNormalizeIPsOutsideForExprs(t *testing.T) {
	tests := []struct{ in, want string }{
		{`[{ ip = ["10.0.0.1", "10.0.0.0/8"] }]`, `[{ ip = ["10.0.0.1/32", "10.0.0.0/8"] }]`},
		{
			`[{ ip = [for i in var.ips : i if i != "10.0.0.1"] }, { ip = ["10.0.0.2"] }]`,
			`[{ ip = [for i in var.ips : i if i != "10.0.0.1"] }, { ip = ["10.0.0.2/32"] }]`,
		},
		// Unparseable source: every address is normalized, as before.
		{`[{ ip = ["10.0.0.1" }]`, `[{ ip = ["10.0.0.1/32" }]`},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, string(NormalizeIPsOutsideForExprs([]byte(tt.in))))
	}
}
