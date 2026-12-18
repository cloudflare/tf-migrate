package zero_trust_gateway_policy

import (
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

// V4ToV5Migrator handles migration of Zero Trust Gateway Policy resources from v4 to v5
type V4ToV5Migrator struct{}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}
	// Register the OLD (v4) resource name: cloudflare_teams_rule
	internal.RegisterMigrator("cloudflare_teams_rule", "v4", "v5", migrator)
	// Also register the NEW (v5) resource name so already-renamed resources are still processed (BUGS-2007)
	internal.RegisterMigrator("cloudflare_zero_trust_gateway_policy", "v4", "v5", migrator)
	return migrator
}

func (m *V4ToV5Migrator) GetResourceType() string {
	// Return the NEW (v5) resource name
	return "cloudflare_zero_trust_gateway_policy"
}

func (m *V4ToV5Migrator) CanHandle(resourceType string) bool {
	// Accept both the OLD (v4) name and the NEW (v5) name.
	// The v5 name is needed when a resource was already renamed (e.g. by a prior
	// partial migration) but its nested blocks were not yet converted (BUGS-2007).
	return resourceType == "cloudflare_teams_rule" ||
		resourceType == "cloudflare_zero_trust_gateway_policy"
}

func (m *V4ToV5Migrator) Preprocess(content string) string {
	// No preprocessing needed - all transformations can be done with HCL helpers
	return content
}

// GetResourceRename implements the ResourceRenamer interface
// This allows the migration tool to collect all resource renames and apply them globally
func (m *V4ToV5Migrator) GetResourceRename() ([]string, string) {
	return []string{"cloudflare_teams_rule"}, "cloudflare_zero_trust_gateway_policy"
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	// Capture original resource type before any modifications (for moved block generation)
	originalResourceType := tfhcl.GetResourceType(block)
	resourceName := tfhcl.GetResourceName(block)

	ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
		Severity: hcl.DiagWarning,
		Summary:  "Action required: review Gateway policy precedence",
		Detail: fmt.Sprintf("%s.%s\n\n"+
			"tf-migrate preserves configured precedence values. The v4 provider applied a hash calculation, "+
			"so live API values may differ from configuration and duplicate configured values may have a distinct live order.\n\n"+
			"Before applying with v5, review the live order of all relevant policies and assign unique precedence values that preserve that order. "+
			"Lower values run first within each processing phase. Do not mix API-derived values for only some policies with configured values for others. "+
			"A planned precedence update can reorder live policies; it is not merely state normalization.\n\n"+
			"See https://developers.cloudflare.com/cloudflare-one/traffic-controls/order-of-enforcement/#manage-precedence-with-terraform",
			originalResourceType, resourceName),
	})

	// Rename resource type: cloudflare_teams_rule → cloudflare_zero_trust_gateway_policy
	// Skip when already v5-named (resource was renamed in a prior migration run).
	if originalResourceType == "cloudflare_teams_rule" {
		tfhcl.RenameResourceType(block, "cloudflare_teams_rule", "cloudflare_zero_trust_gateway_policy")
	}

	body := block.Body()

	// Process rule_settings if it exists
	if ruleSettingsBlock := tfhcl.FindBlockByType(body, "rule_settings"); ruleSettingsBlock != nil {
		m.processRuleSettingsBlock(ruleSettingsBlock)
	}

	// Convert rule_settings block to attribute syntax
	// This must be done AFTER processing nested blocks
	tfhcl.ConvertSingleBlockToAttribute(body, "rule_settings", "rule_settings")

	// Generate moved block only when renaming from v4 name.
	// If already v5-named: no rename, no moved block — just apply attribute conversions above.
	_, newType := m.GetResourceRename()
	if originalResourceType != newType {
		from := originalResourceType + "." + resourceName
		to := newType + "." + resourceName
		movedBlock := tfhcl.CreateMovedBlock(from, to)

		return &transform.TransformResult{
			Blocks:         []*hclwrite.Block{block, movedBlock},
			RemoveOriginal: true,
		}, nil
	}

	return &transform.TransformResult{
		Blocks:         []*hclwrite.Block{block},
		RemoveOriginal: false,
	}, nil
}

// processRuleSettingsBlock processes all nested structures within rule_settings
func (m *V4ToV5Migrator) processRuleSettingsBlock(ruleSettingsBlock *hclwrite.Block) {
	ruleSettingsBody := ruleSettingsBlock.Body()

	// Rename fields at rule_settings level
	tfhcl.RenameAttribute(ruleSettingsBody, "block_page_reason", "block_reason")

	// v4 add_headers maps each header to a string; v5 maps it to a list.
	if attr := ruleSettingsBody.GetAttribute("add_headers"); attr != nil {
		if expr, err := convertAddHeaders(attr); err == nil {
			_ = tfhcl.SetAttributeFromExpressionString(ruleSettingsBody, "add_headers", expr)
		}
	}

	// Convert all nested MaxItems:1 blocks to attributes
	// These blocks need to be converted to attribute syntax with =
	nestedBlocks := []string{
		"audit_ssh",
		"l4override",
		"biso_admin_controls",
		"check_session",
		"egress",
		"untrusted_cert",
		"payload_log",
		"notification_settings",
		"dns_resolvers",
		"resolve_dns_internally",
	}

	for _, blockName := range nestedBlocks {
		// For notification_settings, rename message → msg BEFORE converting
		if blockName == "notification_settings" {
			if notifBlock := tfhcl.FindBlockByType(ruleSettingsBody, "notification_settings"); notifBlock != nil {
				tfhcl.RenameAttribute(notifBlock.Body(), "message", "msg")
			}
		}

		// For biso_admin_controls, rename v1 fields BEFORE converting
		// v1 fields were renamed from disable_* to shortened versions (dp, dd, dcp, dk, du)
		if blockName == "biso_admin_controls" {
			if bisoBlock := tfhcl.FindBlockByType(ruleSettingsBody, "biso_admin_controls"); bisoBlock != nil {
				bisoBody := bisoBlock.Body()
				// Rename v1 fields to shortened versions
				tfhcl.RenameAttribute(bisoBody, "disable_printing", "dp")
				tfhcl.RenameAttribute(bisoBody, "disable_copy_paste", "dcp")
				tfhcl.RenameAttribute(bisoBody, "disable_download", "dd")
				tfhcl.RenameAttribute(bisoBody, "disable_keyboard", "dk")
				tfhcl.RenameAttribute(bisoBody, "disable_upload", "du")
				// Remove disable_clipboard_redirection (no v5 equivalent)
				tfhcl.RemoveAttributes(bisoBody, "disable_clipboard_redirection")
			}
		}

		// For check_session, normalize duration to match API format BEFORE converting
		if blockName == "check_session" {
			if checkSessionBlock := tfhcl.FindBlockByType(ruleSettingsBody, "check_session"); checkSessionBlock != nil {
				m.normalizeDurationAttribute(checkSessionBlock.Body(), "duration")
			}
		}

		// Convert block to attribute syntax.
		// Use recursive conversion for blocks that contain nested blocks.
		if blockName == "dns_resolvers" {
			tfhcl.ConvertBlockToAttributeWithNestedAndArrays(ruleSettingsBody, blockName, map[string]bool{
				"ipv4": true,
				"ipv6": true,
			})
		} else if blockName == "resolve_dns_internally" {
			tfhcl.ConvertBlockToAttributeWithNested(ruleSettingsBody, blockName)
		} else {
			tfhcl.ConvertSingleBlockToAttribute(ruleSettingsBody, blockName, blockName)
		}
	}
}

// convertAddHeaders rewrites a v4 add_headers value (header => string) as v5
// (header => list of strings).
//
// The v4 provider split each value on "," and sent the parts as separate
// header values (inflateTeamsAddHeaders), and it skipped null values. The
// output keeps that behavior, so the v5 config matches what the API holds:
//
//   - a string literal is split now: "a,b" becomes ["a", "b"]
//   - any other value becomes split(",", value)
//   - a value that is already a list is kept
//   - a null value is dropped
//   - a literal null add_headers stays null
//   - any other expression, such as a variable, becomes a null-safe for
//     expression that applies the same split
func convertAddHeaders(attr *hclwrite.Attribute) (string, error) {
	src := []byte(strings.TrimSpace(string(attr.Expr().BuildTokens(nil).Bytes())))
	parsed, diags := hclsyntax.ParseExpression(src, "", hcl.InitialPos)
	if diags.HasErrors() {
		return "", diags
	}
	if isNullLiteral(parsed) {
		return "null", nil
	}
	obj, ok := parsed.(*hclsyntax.ObjectConsExpr)
	if !ok {
		x := string(src)
		if !isSimpleExpression(parsed) {
			x = "(" + x + ")"
		}
		return fmt.Sprintf(`%s == null ? null : { for k, v in %s : k => split(",", v) if v != null }`, x, x), nil
	}
	items := make([]string, 0, len(obj.Items))
	for _, item := range obj.Items {
		key := string(item.KeyExpr.Range().SliceBytes(src))
		value := string(item.ValueExpr.Range().SliceBytes(src))
		switch v := item.ValueExpr.(type) {
		case *hclsyntax.TupleConsExpr:
			// Already a list.
		case *hclsyntax.TemplateExpr:
			if v.IsStringLiteral() {
				lit, _ := v.Value(nil)
				value = string(hclwrite.TokensForValue(splitHeaderValue(lit.AsString())).Bytes())
			} else {
				value = fmt.Sprintf(`split(",", %s)`, value)
			}
		default:
			if isNullLiteral(v) {
				continue
			}
			value = fmt.Sprintf(`split(",", %s)`, value)
		}
		items = append(items, key+" = "+value)
	}
	if len(items) == 0 {
		return "{}", nil
	}
	return "{\n" + strings.Join(items, "\n") + "\n}", nil
}

// splitHeaderValue splits a header value the way the v4 provider did, with
// no trimming.
func splitHeaderValue(s string) cty.Value {
	parts := strings.Split(s, ",")
	vals := make([]cty.Value, len(parts))
	for i, p := range parts {
		vals[i] = cty.StringVal(p)
	}
	return cty.ListVal(vals)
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

// normalizeDurationAttribute normalizes a duration attribute to match API format (e.g., "24h" -> "24h0m0s")
func (m *V4ToV5Migrator) normalizeDurationAttribute(body *hclwrite.Body, attrName string) {
	attr := body.GetAttribute(attrName)
	if attr == nil {
		return
	}

	// Extract the string value
	durationStr := tfhcl.ExtractStringFromAttribute(attr)
	if durationStr == "" {
		return
	}

	// Parse and normalize the duration
	d, err := time.ParseDuration(durationStr)
	if err != nil {
		return // Keep original if parsing fails
	}

	// time.Duration.String() returns the verbose format (e.g., "24h0m0s")
	normalized := d.String()
	if normalized != durationStr {
		tfhcl.SetAttribute(body, attrName, normalized)
	}
}
