package hcl

import (
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConvertDynamicBlocks(t *testing.T) {
	object := func(b *hclwrite.Body) string { return ConvertDynamicBlockToObject(b, "x") }
	list := func(b *hclwrite.Body) string { return ConvertDynamicBlocksToNullableList(b, "x") }
	toMap := func(b *hclwrite.Body) string { return ConvertDynamicBlockToMap(b, "x", "name", "values") }
	dyn := func(forEach, content string) string {
		return "dynamic \"x\" {\n  for_each = " + forEach + "\n  content {\n" + content + "\n  }\n}\n"
	}

	for _, tc := range []struct {
		name    string
		convert func(*hclwrite.Body) string
		in      string
		want    string // the whole output, ignoring whitespace; empty means left alone
		reason  string
	}{
		{"object, on when true", object, dyn("var.on ? [1] : []", "a = var.a"), "x = var.on ? { a = var.a } : null", ""},
		{"object, on when false", object, dyn("var.off ? [] : [1]", "a = var.a"), "x = var.off ? null : { a = var.a }", ""},
		{"object, parentheses and a line break", object, dyn("(var.a\n && var.b ? [1] : [])", "a = 1"), "x = (var.a && var.b) ? { a = 1 } : null", ""},
		{"object, toggle that uses the iterator", object, dyn("var.on ? [var.a] : []", "a = x.value"),
			"x = one([for k, v in var.on ? [var.a] : [] : { a = v }])", ""},
		{"object, collection", object, dyn("var.xs", "a = x.value.a\nb = x.key"), "x = one([for k, v in var.xs : { a = v.a b = k }])", ""},
		{"object, custom iterator", object, "dynamic \"x\" {\n for_each = var.xs\n iterator = it\n content {\n a = it.value\n b = var.x.value\n }\n}\n",
			"x = one([for k, v in var.xs : { a = v b = var.x.value }])", ""},
		{"object, enclosing each", object, dyn("each.value.xs", "a = each.value.name\nb = x.value"),
			"x = one([for k, v in each.value.xs : { a = each.value.name b = v }])", ""},
		{"object, with a static block", object, "x {\n a = 1\n}\n" + dyn("var.xs", "a = 1"), "", "more than one x block"},
		{"object, nested block", object, dyn("var.xs", "y {\n}"), "", "nested blocks"},
		{"object, no content", object, "dynamic \"x\" {\n for_each = var.xs\n}\n", "", "no content block"},
		{"object, no for_each", object, "dynamic \"x\" {\n content {\n }\n}\n", "", "no for_each"},
		{"object, inner loop would capture the iterator", object, dyn("var.xs", "a = [for v in var.ys : \"${x.value}-${v}\"]"), "", "already uses k or v"},
		{"object, inner loop over the iterator", object, dyn("var.xs", "a = [for v in x.value : v.id]"),
			"x = one([for k, v in var.xs : { a = [for v in v : v.id] }])", ""},

		{"list, collection", list, dyn("var.xs", "a = x.value"), "x = length(var.xs) > 0 ? [for k, v in var.xs : { a = v }] : null", ""},
		{"list, toggle", list, dyn("var.on ? [1] : []", "a = 1"), "x = var.on ? [{ a = 1 }] : null", ""},
		{"list, static then dynamic", list, "x {\n a = 0\n}\n" + dyn("var.xs", "a = x.value"),
			"x = concat([{ a = 0 }], [for k, v in var.xs : { a = v }],)", ""},
		{"list, two dynamic", list, dyn("var.xs", "a = x.value") + dyn("var.ys", "a = x.key"),
			"x = length(var.xs) + length(var.ys) > 0 ? concat([for k, v in var.xs : { a = v }], [for k, v in var.ys : { a = k }],) : null", ""},
		{"list, inner loop would capture the iterator", list, dyn("var.xs", "a = [for k in var.ys : x.value]"), "", "already uses k or v"},

		{"map, literal key", toMap, dyn("var.on ? [1] : []", "name = \"Host\"\nvalues = [var.h]"), "x = var.on ? { \"Host\" = [var.h] } : null", ""},
		{"map, expression key", toMap, dyn("var.on ? [1] : []", "name = var.n\nvalues = [var.h]"), "x = var.on ? { (var.n) = [var.h] } : null", ""},
		{"map, collection", toMap, dyn("var.xs", "name = x.key\nvalues = x.value"),
			"x = length(var.xs) > 0 ? { for k, v in var.xs : k => v } : null", ""},
		{"map, no values", toMap, dyn("var.xs", "name = x.key"), "", "no values attribute"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, diags := hclwrite.ParseConfig([]byte(tc.in), "test.tf", hcl.InitialPos)
			require.False(t, diags.HasErrors(), diags)

			reason := tc.convert(file.Body())
			out := string(hclwrite.Format(file.Bytes()))
			_, diags = hclwrite.ParseConfig([]byte(out), "out.tf", hcl.InitialPos)
			require.False(t, diags.HasErrors(), "%v\n%s", diags, out)

			want := tc.want
			if want == "" {
				want = tc.in
				require.NotEmpty(t, reason)
			}
			assert.Contains(t, reason, tc.reason)
			if tc.reason == "" {
				assert.Empty(t, reason)
			}
			squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
			assert.Equal(t, squash(want), squash(out))
		})
	}
}
