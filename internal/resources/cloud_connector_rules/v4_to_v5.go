package cloud_connector_rules

import (
	"fmt"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

const resourceType = "cloudflare_cloud_connector_rules"

// V4ToV5Migrator migrates cloudflare_cloud_connector_rules from v4 to v5.
//
// v4 rules are blocks with a provider attribute and a parameters block. v5
// rules are a list attribute, provider is renamed cloud_connector_rules_provider,
// and parameters becomes an object.
type V4ToV5Migrator struct{}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}
	internal.RegisterMigrator(resourceType, "v4", "v5", migrator)
	return migrator
}

func (m *V4ToV5Migrator) GetResourceType() string          { return resourceType }
func (m *V4ToV5Migrator) CanHandle(t string) bool          { return t == resourceType }
func (m *V4ToV5Migrator) Preprocess(content string) string { return content }

// GetResourceRename implements the ResourceRenamer interface. The name is unchanged.
func (m *V4ToV5Migrator) GetResourceRename() ([]string, string) {
	return []string{resourceType}, resourceType
}

// GetInvalidAttributeReferences flags cross-file .rules references, whose
// entries rename provider to cloud_connector_rules_provider.
func (m *V4ToV5Migrator) GetInvalidAttributeReferences() []transform.InvalidAttributeReference {
	return []transform.InvalidAttributeReference{
		{ResourceType: resourceType, Attribute: "rules", ReviewOnly: true,
			Suggestion: "In v5, each rule's provider field is named cloud_connector_rules_provider. Update expressions that read .provider from rules entries."},
	}
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	if reason := convertRules(block.Body()); reason != "" {
		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary:  fmt.Sprintf("Action required: rewrite dynamic rules on %s.%s", resourceType, tfhcl.GetResourceName(block)),
			Detail: fmt.Sprintf(`The rules blocks can't be converted automatically: %s.
They're left in place, but v5 expects a list attribute, so the configuration
won't validate until you rewrite them, for example:

  rules = [for k, v in <for_each> : {
    expression                     = v.expression
    cloud_connector_rules_provider = "aws_s3"
    parameters                     = { host = v.host }
  }]

File: %s`, reason, ctx.FilePath),
		})
	}

	return &transform.TransformResult{Blocks: []*hclwrite.Block{block}}, nil
}

// convertRules turns static and dynamic rules blocks into a list attribute.
// Rules are an ordered list, so mixed blocks become a concat() in source order.
// It returns a reason, and changes nothing, when a block can't be converted.
func convertRules(body *hclwrite.Body) string {
	var rules []*hclwrite.Block
	hasDynamic := false
	for _, b := range body.Blocks() {
		content := b
		if isDynamicRules(b) {
			hasDynamic = true
			if b.Body().GetAttribute("for_each") == nil {
				return "a dynamic block has no for_each"
			}
			if content = tfhcl.FindBlockByType(b.Body(), "content"); content == nil {
				return "a dynamic block has no content block"
			}
		} else if b.Type() != "rules" {
			continue
		}
		for _, nested := range content.Body().Blocks() {
			if nested.Type() != "parameters" {
				return fmt.Sprintf("a rule has a nested %s block", nested.Type())
			}
		}
		rules = append(rules, b)
	}

	if !hasDynamic {
		tfhcl.ConvertBlocksToAttributeList(body, "rules", func(b *hclwrite.Block) { transformRule(b.Body()) })
		return ""
	}

	var lists, static []hclwrite.Tokens
	flushStatic := func() {
		if len(static) > 0 {
			lists = append(lists, hclwrite.TokensForTuple(static))
			static = nil
		}
	}
	for _, b := range rules {
		if !isDynamicRules(b) {
			transformRule(b.Body())
			static = append(static, tfhcl.BuildObjectFromBlock(b))
			continue
		}
		flushStatic()
		transformRule(tfhcl.FindBlockByType(b.Body(), "content").Body())
		tokens, ok, reason := tfhcl.BuildDynamicForListTokens(b, "rules")
		if !ok {
			return reason
		}
		lists = append(lists, tokens)
	}
	flushStatic()

	value := lists[0]
	if len(lists) > 1 {
		value = tfhcl.BuildConcatExpression(lists)
	}
	for _, b := range rules {
		body.RemoveBlock(b)
	}
	body.SetAttributeRaw("rules", value)
	return ""
}

func isDynamicRules(b *hclwrite.Block) bool {
	return b.Type() == "dynamic" && len(b.Labels()) == 1 && b.Labels()[0] == "rules"
}

func transformRule(rule *hclwrite.Body) {
	tfhcl.RenameAttribute(rule, "provider", "cloud_connector_rules_provider")
	tfhcl.ConvertSingleBlockToAttribute(rule, "parameters", "parameters")
}
