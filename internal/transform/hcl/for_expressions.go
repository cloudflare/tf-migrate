package hcl

import (
	"regexp"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
)

// SourceExpr is a parsed expression that is written back exactly as it
// appears in the source it was parsed from, instead of being re-printed from
// its syntax tree.
type SourceExpr struct {
	hclsyntax.Expression
	Src []byte
}

// Tokens returns the tokens of the expression's source.
func (e *SourceExpr) Tokens() hclwrite.Tokens {
	f, diags := hclwrite.ParseConfig(append([]byte("x = "), e.Src...), "", hcl.InitialPos)
	if diags.HasErrors() {
		// KeepForExprSource only wraps parts that parse on their own.
		return hclwrite.Tokens{{Type: hclsyntax.TokenIdent, Bytes: e.Src}}
	}
	return f.Body().GetAttribute("x").Expr().BuildTokens(nil)
}

// KeepForExprSource replaces the collection, key, value and if-clause
// expressions of every for expression within expr with SourceExpr values
// holding their bytes in src, the source expr was parsed from. Printed with
// ForExprTokens, a for expression then keeps those parts byte for byte. A part
// that can't be taken from src on its own is left as it is.
func KeepForExprSource(expr hclsyntax.Expression, src []byte) {
	var fors []*hclsyntax.ForExpr
	hclsyntax.VisitAll(expr, func(n hclsyntax.Node) hcl.Diagnostics {
		if f, ok := n.(*hclsyntax.ForExpr); ok {
			fors = append(fors, f)
		}
		return nil
	})

	keep := func(e hclsyntax.Expression) hclsyntax.Expression {
		if e == nil {
			return nil
		}
		r := e.Range()
		if r.Start.Byte < 0 || r.End.Byte > len(src) || r.Start.Byte >= r.End.Byte {
			return e
		}
		part := r.SliceBytes(src)
		if _, diags := hclsyntax.ParseExpression(part, "", hcl.InitialPos); diags.HasErrors() {
			return e
		}
		return &SourceExpr{Expression: e, Src: part}
	}

	for _, f := range fors {
		f.CollExpr = keep(f.CollExpr)
		f.KeyExpr = keep(f.KeyExpr)
		f.ValExpr = keep(f.ValExpr)
		f.CondExpr = keep(f.CondExpr)
	}
}

// ForExprTokens prints a for expression, using build for its collection,
// key, value and condition. It keeps the key variable, the object form
// ({for k, v in ... : k => v}), grouping (...) and the if clause.
func ForExprTokens(e *hclsyntax.ForExpr, build func(hclsyntax.Expression) hclwrite.Tokens) hclwrite.Tokens {
	var tokens hclwrite.Tokens
	add := func(typ hclsyntax.TokenType, s string, spaceBefore bool) {
		tok := &hclwrite.Token{Type: typ, Bytes: []byte(s)}
		if spaceBefore {
			tok.SpacesBefore = 1
		}
		tokens = append(tokens, tok)
	}
	addExpr := func(expr hclsyntax.Expression) {
		exprTokens := build(expr)
		if len(exprTokens) > 0 {
			exprTokens[0].SpacesBefore = 1
		}
		tokens = append(tokens, exprTokens...)
	}

	openType, closeType := hclsyntax.TokenOBrack, hclsyntax.TokenCBrack
	openStr, closeStr := "[", "]"
	if e.KeyExpr != nil {
		openType, closeType = hclsyntax.TokenOBrace, hclsyntax.TokenCBrace
		openStr, closeStr = "{", "}"
	}

	add(openType, openStr, false)
	add(hclsyntax.TokenIdent, "for", false)
	if e.KeyVar != "" {
		add(hclsyntax.TokenIdent, e.KeyVar, true)
		add(hclsyntax.TokenComma, ",", false)
	}
	add(hclsyntax.TokenIdent, e.ValVar, true)
	add(hclsyntax.TokenIdent, "in", true)
	addExpr(e.CollExpr)
	add(hclsyntax.TokenColon, ":", true)
	if e.KeyExpr != nil {
		addExpr(e.KeyExpr)
		add(hclsyntax.TokenFatArrow, "=>", true)
	}
	addExpr(e.ValExpr)
	if e.Group {
		add(hclsyntax.TokenEllipsis, "...", false)
	}
	if e.CondExpr != nil {
		add(hclsyntax.TokenIdent, "if", true)
		addExpr(e.CondExpr)
	}
	add(closeType, closeStr, false)
	return tokens
}

var quotedIPv4 = regexp.MustCompile(`"(\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}(/\d+)?)"`)

// NormalizeIPsOutsideFilteredForExprs adds /32 to every quoted IPv4 address
// without a prefix length in src, an HCL expression, except inside for
// expressions that have an if clause, which are left as written. Such a for
// expression is copied to the output as it is, and its if clause has to keep
// comparing against the same values its collection yields:
// [for ip in ["10.0.0.1", "10.0.0.2"] : ip if ip != "10.0.0.1"] must not get
// "10.0.0.1/32" in its collection, or the filter would no longer exclude it.
// If src doesn't parse, every address is normalized.
func NormalizeIPsOutsideFilteredForExprs(src []byte) []byte {
	var skip []hcl.Range
	if expr, diags := hclsyntax.ParseExpression(src, "", hcl.InitialPos); !diags.HasErrors() {
		hclsyntax.VisitAll(expr, func(n hclsyntax.Node) hcl.Diagnostics {
			if f, ok := n.(*hclsyntax.ForExpr); ok && f.CondExpr != nil {
				skip = append(skip, f.Range())
			}
			return nil
		})
	}

	var out []byte
	last := 0
	for _, m := range quotedIPv4.FindAllSubmatchIndex(src, -1) {
		start, end := m[0], m[1]
		if m[4] >= 0 || inRanges(start, end, skip) {
			// Already has a prefix length, or is in a filtered for expression
			continue
		}
		out = append(out, src[last:start]...)
		out = append(out, '"')
		out = append(out, src[m[2]:m[3]]...)
		out = append(out, "/32\""...)
		last = end
	}
	return append(out, src[last:]...)
}

func inRanges(start, end int, ranges []hcl.Range) bool {
	for _, r := range ranges {
		if start >= r.Start.Byte && end <= r.End.Byte {
			return true
		}
	}
	return false
}
