package hcl

import (
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestForExprTokens_KeepsSource(t *testing.T) {
	tests := []string{
		`[for e in var.emails : e]`,
		`[for k, v in var.flags : k if v]`,
		`[for u in var.users : u.email if !contains(concat(var.blocked...), u.email)]`,
		`[for e in var.emails : e if can(regex("@example\\.com$", e))]`,
		`[for e in var.emails : e if split("@", e)[1] == "example.com"]`,
		`[for u in var.users : u.email if u.active && (u.role == "admin" ? true : u.on_call)]`,
		`[for u in var.users : u.email if !contains(var.blocked[*].email, u.email)]`,
		`{ for k, v in var.users : v.team => k... if v.active }`,
	}
	for _, src := range tests {
		t.Run(src, func(t *testing.T) {
			expr, diags := hclsyntax.ParseExpression([]byte(src), "", hcl.InitialPos)
			require.False(t, diags.HasErrors(), diags.Error())
			KeepForExprSource(expr, []byte(src))

			forExpr := expr.(*hclsyntax.ForExpr)
			// Nothing but source parts reach build
			build := func(e hclsyntax.Expression) hclwrite.Tokens {
				source, ok := e.(*SourceExpr)
				require.True(t, ok, "%T was not taken from source", e)
				return source.Tokens()
			}
			got := hclwrite.Format(ForExprTokens(forExpr, build).Bytes())
			assert.Equal(t, src, string(got))
		})
	}
}

func TestNormalizeIPsOutsideFilteredForExprs(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "addresses outside a for expression",
			src:  `[{ ip = ["10.0.0.1", "10.0.0.0/24"] }]`,
			want: `[{ ip = ["10.0.0.1/32", "10.0.0.0/24"] }]`,
		},
		{
			name: "addresses inside a for expression without an if clause",
			src:  `[{ ip = [for i in ["10.0.0.1", "10.0.0.0/24"] : i] }]`,
			want: `[{ ip = [for i in ["10.0.0.1/32", "10.0.0.0/24"] : i] }]`,
		},
		{
			name: "filtered for expression inside an unfiltered one",
			src:  `[for l in [["10.0.0.1"], [for i in ["10.0.0.2"] : i if i != "10.0.0.2"]] : l]`,
			want: `[for l in [["10.0.0.1/32"], [for i in ["10.0.0.2"] : i if i != "10.0.0.2"]] : l]`,
		},
		{
			name: "addresses inside a for expression with an if clause",
			src:  `[{ ip = [for i in ["10.0.0.1", "10.0.0.2"] : i if i != "10.0.0.1"], geo = ["US"] }, { ip = ["192.168.0.1"] }]`,
			want: `[{ ip = [for i in ["10.0.0.1", "10.0.0.2"] : i if i != "10.0.0.1"], geo = ["US"] }, { ip = ["192.168.0.1/32"] }]`,
		},
		{
			name: "source that doesn't parse",
			src:  `[{ ip = ["10.0.0.1"] `,
			want: `[{ ip = ["10.0.0.1/32"] `,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, string(NormalizeIPsOutsideFilteredForExprs([]byte(tt.src))))
		})
	}
}
