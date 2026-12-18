package pages_project

import (
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"

	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

// convertEnvVars replaces the v4 environment_variables and secrets maps in a
// preview or production deployment config with the v5 env_vars map.
//
// v5 has no environment_variables or secrets attribute, and Terraform drops
// unknown keys from an object assigned to a nested attribute without an
// error. Left in place, both maps validate and the plan removes every
// variable.
//
// The output matches the provider's state upgrade (MergeEnvVarsAndSecrets*):
// environment_variables entries become { type = "plain_text", value = v },
// secrets entries become { type = "secret_text", value = v }, a secret wins
// over a variable with the same name, and literal empty or null maps are
// left out (null), as in the upgraded state. A variable or other expression
// that is empty or null at plan time gives env_vars = {}.
func convertEnvVars(body *hclwrite.Body) error {
	sources := []struct{ attr, varType string }{
		{"environment_variables", "plain_text"},
		{"secrets", "secret_text"},
	}

	type entry struct{ key, value string }
	var parts []string  // merge() arguments, in order
	var literal []entry // entries of the current run of literal maps
	var found bool

	flush := func() {
		if len(literal) == 0 {
			return
		}
		lines := make([]string, len(literal))
		for i, e := range literal {
			lines[i] = e.key + " = " + e.value
		}
		parts = append(parts, "{\n"+strings.Join(lines, "\n")+"\n}")
		literal = nil
	}

	for _, s := range sources {
		attr := body.GetAttribute(s.attr)
		if attr == nil {
			continue
		}
		found = true
		src := []byte(strings.TrimSpace(string(attr.Expr().BuildTokens(nil).Bytes())))
		parsed, diags := hclsyntax.ParseExpression(src, "", hcl.InitialPos)
		if diags.HasErrors() {
			return diags
		}
		if isNullLiteral(parsed) {
			continue
		}
		obj, ok := parsed.(*hclsyntax.ObjectConsExpr)
		if !ok {
			// A variable or other expression: convert each entry at plan time.
			flush()
			x := string(src)
			if !isSimpleExpression(parsed) {
				x = "(" + x + ")"
			}
			parts = append(parts, fmt.Sprintf(
				`%s == null ? {} : { for k, v in %s : k => { type = %q, value = v } }`, x, x, s.varType))
			continue
		}
		for _, item := range obj.Items {
			if isNullLiteral(item.ValueExpr) {
				continue
			}
			key := string(item.KeyExpr.Range().SliceBytes(src))
			value := string(item.ValueExpr.Range().SliceBytes(src))
			e := entry{key, fmt.Sprintf(`{ type = %q, value = %s }`, s.varType, value)}
			// A later entry with the same name replaces an earlier literal one.
			for i := range literal {
				if normalizeKey(literal[i].key) == normalizeKey(key) {
					literal = append(literal[:i], literal[i+1:]...)
					break
				}
			}
			literal = append(literal, e)
		}
	}
	flush()

	if !found {
		return nil
	}
	tfhcl.RemoveAttributes(body, "environment_variables", "secrets")

	switch len(parts) {
	case 0:
		return nil
	case 1:
		return tfhcl.SetAttributeFromExpressionString(body, "env_vars", parts[0])
	default:
		return tfhcl.SetAttributeFromExpressionString(body, "env_vars", "merge("+strings.Join(parts, ", ")+")")
	}
}

// normalizeKey makes `FOO` and `"FOO"` compare equal.
func normalizeKey(key string) string {
	return strings.Trim(strings.TrimSpace(key), `"`)
}

func isNullLiteral(expr hclsyntax.Expression) bool {
	lit, ok := expr.(*hclsyntax.LiteralValueExpr)
	return ok && lit.Val.IsNull()
}

// isSimpleExpression reports whether expr can be repeated in a larger
// expression without parentheses.
func isSimpleExpression(expr hclsyntax.Expression) bool {
	switch expr.(type) {
	case *hclsyntax.ScopeTraversalExpr, *hclsyntax.RelativeTraversalExpr,
		*hclsyntax.FunctionCallExpr, *hclsyntax.IndexExpr, *hclsyntax.ParenthesesExpr:
		return true
	}
	return false
}
