package zero_trust_access_group

import (
	"fmt"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

// hasObjectForSelector reports whether a condition list such as
// [{ email = { for k, v in var.m : k => v } }] sets a selector to an object
// for expression, which can't be turned into a list of v5 selector objects.
func hasObjectForSelector(expr hclsyntax.Expression) bool {
	tup, ok := expr.(*hclsyntax.TupleConsExpr)
	if !ok {
		return false
	}
	for _, elem := range tup.Exprs {
		obj, ok := elem.(*hclsyntax.ObjectConsExpr)
		if !ok {
			continue
		}
		for _, item := range obj.Items {
			if forExpr, ok := item.ValueExpr.(*hclsyntax.ForExpr); ok && forExpr.KeyExpr != nil {
				return true
			}
		}
	}
	return false
}

// warnForExpressionNotMigrated reports a condition attribute left in its v4
// form because it holds a for expression tf-migrate can't migrate.
func warnForExpressionNotMigrated(ctx *transform.Context, body *hclwrite.Body, resourceType, resourceName, attrName string) {
	tfhcl.AppendWarningComment(body, fmt.Sprintf(
		"%s was not migrated because it holds a for expression tf-migrate can't convert. Rewrite it by hand, for example [for u in var.users : { email = { email = u.email } } if u.active]", attrName))
	ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
		Severity: hcl.DiagWarning,
		Summary:  fmt.Sprintf("Action required: for expression not migrated in %s on %s.%s", attrName, resourceType, resourceName),
		Detail: fmt.Sprintf("%s is left as written in v4 form, which v5 does not accept. "+
			"In v5 each selector is its own object in the list, so a for expression must produce those objects, "+
			"keeping any if clause so the rule matches the same identities. For example:\n\n"+
			"  %s = [for u in var.users : { email = { email = u.email } } if u.active]", attrName, attrName),
	})
}

// hasForSelector reports whether a condition list sets any selector to a for
// expression.
func hasForSelector(expr hclsyntax.Expression) bool {
	tup, ok := expr.(*hclsyntax.TupleConsExpr)
	if !ok {
		return false
	}
	for _, elem := range tup.Exprs {
		obj, ok := elem.(*hclsyntax.ObjectConsExpr)
		if !ok {
			continue
		}
		for _, item := range obj.Items {
			if _, ok := item.ValueExpr.(*hclsyntax.ForExpr); ok {
				return true
			}
		}
	}
	return false
}
