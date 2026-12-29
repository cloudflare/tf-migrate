package hcl

import (
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
)

// ConvertBlocksToListWithDynamic converts blocks of a type to a list attribute
// when at least one of them is a dynamic block, keeping source order. preProcess
// is called on each static block and each content block first (can be nil). It
// returns a reason, and leaves the blocks in place, when a block can't be
// converted.
func ConvertBlocksToListWithDynamic(body *hclwrite.Body, blockType string, preProcess func(*hclwrite.Block)) string {
	type segment struct {
		static  []*hclwrite.Block
		dynamic *hclwrite.Block
	}
	var segments []*segment
	var all []*hclwrite.Block
	for _, b := range body.Blocks() {
		switch {
		case b.Type() == blockType:
			if len(segments) == 0 || segments[len(segments)-1].dynamic != nil {
				segments = append(segments, &segment{})
			}
			segments[len(segments)-1].static = append(segments[len(segments)-1].static, b)
		case b.Type() == "dynamic" && len(b.Labels()) > 0 && b.Labels()[0] == blockType:
			segments = append(segments, &segment{dynamic: b})
		default:
			continue
		}
		all = append(all, b)
	}

	// Check every dynamic block before changing anything.
	for _, seg := range segments {
		if seg.dynamic == nil {
			continue
		}
		dynBody := seg.dynamic.Body()
		if dynBody.GetAttribute("for_each") == nil {
			return "a dynamic block has no for_each"
		}
		content := FindBlockByType(dynBody, "content")
		if content == nil {
			return "a dynamic block has no content block"
		}
		for _, nested := range content.Body().Blocks() {
			if nested.Type() == "dynamic" {
				return "the content block has a nested dynamic block"
			}
		}
	}

	var lists []hclwrite.Tokens
	for _, seg := range segments {
		if seg.dynamic == nil {
			var elems []hclwrite.Tokens
			for _, rb := range seg.static {
				if preProcess != nil {
					preProcess(rb)
				}
				elems = append(elems, BuildObjectFromBlock(rb))
			}
			lists = append(lists, hclwrite.TokensForTuple(elems))
			continue
		}
		if preProcess != nil {
			preProcess(FindBlockByType(seg.dynamic.Body(), "content"))
		}
		tokens, ok, reason := BuildDynamicForListTokens(seg.dynamic, blockType)
		if !ok {
			return reason
		}
		lists = append(lists, tokens)
	}

	value := lists[0]
	if len(lists) > 1 {
		value = BuildConcatExpression(lists)
	}
	for _, b := range all {
		body.RemoveBlock(b)
	}
	body.SetAttributeRaw(blockType, value)
	return ""
}

// The Convert functions below replace a dynamic block with the attribute v5
// uses. Like v4, which generated no block when for_each was empty, they set the
// attribute to null in that case: [] and {} count as set, so v5 can plan a
// change or reject them. Each returns a reason, and leaves the blocks in place,
// when it can't convert them. body must have a dynamic block of blockType.

// ConvertDynamicBlockToObject converts a dynamic block to a single object.
func ConvertDynamicBlockToObject(body *hclwrite.Body, blockType string) string {
	d, reason := onlyDynamicBlock(body, blockType)
	if reason != "" {
		return reason
	}
	if value, ok := d.toggled(d.object("", "")); ok {
		return d.replace(body, value)
	}
	return d.replace(body, fmt.Sprintf("one([for k, v in %s : %s])", d.forEach, d.object("k", "v")))
}

// ConvertDynamicBlockToMap converts a dynamic block to a map, using one content
// attribute as the key and another as the value.
func ConvertDynamicBlockToMap(body *hclwrite.Body, blockType, keyAttr, valueAttr string) string {
	d, reason := onlyDynamicBlock(body, blockType)
	if reason != "" {
		return reason
	}
	for _, name := range []string{keyAttr, valueAttr} {
		if d.content.Body().GetAttribute(name) == nil {
			return fmt.Sprintf("the content block has no %s attribute", name)
		}
	}
	// Parentheses let the key be any expression.
	entry := fmt.Sprintf("{ (%s) = %s }", d.attr(keyAttr, "", ""), d.attr(valueAttr, "", ""))
	if _, ok := JoinQuotedLiteral(d.content.Body().GetAttribute(keyAttr).Expr().BuildTokens(nil)); ok {
		entry = fmt.Sprintf("{ %s = %s }", d.attr(keyAttr, "", ""), d.attr(valueAttr, "", ""))
	}
	if value, ok := d.toggled(entry); ok {
		return d.replace(body, value)
	}
	return d.replace(body, fmt.Sprintf("length(%s) > 0 ? { for k, v in %s : %s => %s } : null",
		d.forEach, d.forEach, d.attr(keyAttr, "k", "v"), d.attr(valueAttr, "k", "v")))
}

// ConvertDynamicBlocksToNullableList is ConvertBlocksToListWithDynamic for an
// attribute where an empty list isn't the same as leaving it out.
func ConvertDynamicBlocksToNullableList(body *hclwrite.Body, blockType string) string {
	if d, reason := onlyDynamicBlock(body, blockType); reason == "" {
		if value, ok := d.toggled("[" + d.object("", "") + "]"); ok {
			return d.replace(body, value)
		}
	}

	var lengths []string
	for _, b := range body.Blocks() {
		if labels := b.Labels(); b.Type() == "dynamic" && len(labels) > 0 && labels[0] == blockType {
			if fe := b.Body().GetAttribute("for_each"); fe != nil {
				lengths = append(lengths, "length("+exprText(fe)+")")
			}
		}
	}
	hasStatic := FindBlockByType(body, blockType) != nil

	if reason := ConvertBlocksToListWithDynamic(body, blockType, nil); reason != "" || hasStatic {
		return reason // a static block means the list is never empty
	}
	value := fmt.Sprintf("%s > 0 ? %s : null", strings.Join(lengths, " + "), exprText(body.GetAttribute(blockType)))
	if err := SetAttributeFromExpressionString(body, blockType, value); err != nil {
		return "the result could not be parsed"
	}
	return ""
}

type dynamicBlock struct {
	block     *hclwrite.Block
	blockType string
	forEach   string
	iterator  string
	content   *hclwrite.Block
}

// onlyDynamicBlock parses the dynamic block for blockType, or returns a reason
// when it isn't the only block of that type or can't become an expression.
func onlyDynamicBlock(body *hclwrite.Body, blockType string) (*dynamicBlock, string) {
	count := len(FindBlocksByType(body, blockType))
	for _, b := range body.Blocks() {
		if labels := b.Labels(); b.Type() == "dynamic" && len(labels) > 0 && labels[0] == blockType {
			count++
		}
	}
	if count > 1 {
		return nil, fmt.Sprintf("there is more than one %s block", blockType)
	}

	block := FindDynamicBlockFor(body, blockType)
	forEach := block.Body().GetAttribute("for_each")
	if forEach == nil {
		return nil, "the dynamic block has no for_each"
	}
	content := FindBlockByType(block.Body(), "content")
	if content == nil {
		return nil, "the dynamic block has no content block"
	}
	if len(content.Body().Blocks()) > 0 {
		return nil, "the content block contains nested blocks"
	}
	d := &dynamicBlock{block, blockType, exprText(forEach), dynamicIterator(block, blockType), content}
	if loopCapturesIterator(content, d.iterator) {
		return nil, "a for expression in the content block already uses k or v"
	}
	return d, ""
}

// attr returns a content attribute's expression with the iterator's key and
// value replaced, or unchanged when keyVar is empty.
func (d *dynamicBlock) attr(name, keyVar, valVar string) string {
	tokens := d.content.Body().GetAttribute(name).Expr().BuildTokens(nil)
	if keyVar != "" {
		tokens = RewriteDynamicIteratorRefs(tokens, d.iterator, keyVar, valVar)
	}
	return strings.TrimSpace(string(tokens.Bytes()))
}

func (d *dynamicBlock) object(keyVar, valVar string) string {
	var b strings.Builder
	b.WriteString("{\n")
	for _, a := range AttributesOrdered(d.content.Body()) {
		fmt.Fprintf(&b, "%s = %s\n", a.Name, d.attr(a.Name, keyVar, valVar))
	}
	b.WriteString("}")
	return b.String()
}

// toggled returns "condition ? value : null" when for_each only turns the block
// on or off, as in cond ? [1] : [], and the content doesn't use the iterator.
func (d *dynamicBlock) toggled(value string) (string, bool) {
	for _, a := range d.content.Body().Attributes() {
		if usesVariable(parseExpr(exprText(a)), d.iterator) {
			return "", false
		}
	}
	cond, ok := unwrapParens(parseExpr(d.forEach)).(*hclsyntax.ConditionalExpr)
	if !ok {
		return "", false
	}
	test := string(cond.Condition.Range().SliceBytes([]byte(d.forEach)))
	if strings.Contains(test, "\n") {
		test = "(" + test + ")" // a line break ends an expression outside brackets
	}
	switch t, f := tupleLen(cond.TrueResult), tupleLen(cond.FalseResult); {
	case t == 1 && f == 0:
		return fmt.Sprintf("%s ? %s : null", test, value), true
	case t == 0 && f == 1:
		return fmt.Sprintf("%s ? null : %s", test, value), true
	}
	return "", false
}

func (d *dynamicBlock) replace(body *hclwrite.Body, value string) string {
	if err := SetAttributeFromExpressionString(body, d.blockType, value); err != nil {
		return "the result could not be parsed"
	}
	body.RemoveBlock(d.block)
	return ""
}

// dynamicIterator returns the name a dynamic block's content uses for the
// current element: the iterator attribute, or the generated block type.
func dynamicIterator(block *hclwrite.Block, blockType string) string {
	if it := block.Body().GetAttribute("iterator"); it != nil {
		return strings.Trim(exprText(it), `"`)
	}
	return blockType
}

// loopCapturesIterator reports whether a for expression in content binds k or v
// and uses the iterator inside. Replacing the iterator with k or v there would
// point it at the inner loop's variable instead.
func loopCapturesIterator(content *hclwrite.Block, iterator string) bool {
	captured := false
	for _, a := range content.Body().Attributes() {
		expr := parseExpr(exprText(a))
		if expr == nil {
			continue
		}
		_ = hclsyntax.VisitAll(expr, func(node hclsyntax.Node) hcl.Diagnostics {
			loop, ok := node.(*hclsyntax.ForExpr)
			if !ok || (loop.KeyVar != "k" && loop.KeyVar != "v" && loop.ValVar != "k" && loop.ValVar != "v") {
				return nil
			}
			for _, sub := range []hclsyntax.Expression{loop.KeyExpr, loop.ValExpr, loop.CondExpr} {
				captured = captured || usesVariable(sub, iterator)
			}
			return nil
		})
	}
	return captured
}

func usesVariable(expr hclsyntax.Expression, name string) bool {
	if expr == nil {
		return false
	}
	for _, v := range expr.Variables() {
		if v.RootName() == name {
			return true
		}
	}
	return false
}

// tupleLen returns the number of elements in a list literal, or -1.
func tupleLen(expr hclsyntax.Expression) int {
	if tuple, ok := unwrapParens(expr).(*hclsyntax.TupleConsExpr); ok {
		return len(tuple.Exprs)
	}
	return -1
}

func unwrapParens(expr hclsyntax.Expression) hclsyntax.Expression {
	for {
		p, ok := expr.(*hclsyntax.ParenthesesExpr)
		if !ok {
			return expr
		}
		expr = p.Expression
	}
}

func exprText(attr *hclwrite.Attribute) string {
	return strings.TrimSpace(string(attr.Expr().BuildTokens(nil).Bytes()))
}

// parseExpr returns nil when src doesn't parse.
func parseExpr(src string) hclsyntax.Expression {
	expr, diags := hclsyntax.ParseExpression([]byte(src), "expr", hcl.InitialPos)
	if diags.HasErrors() {
		return nil
	}
	return expr
}
