package cloud_connector_rules

import (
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
	body := block.Body()
	staticFirst := false

	for i, b := range body.Blocks() {
		switch {
		case b.Type() == "rules":
			staticFirst = staticFirst || i == firstRulesBlock(body)
			transformRule(b.Body())
		case b.Type() == "dynamic" && len(b.Labels()) == 1 && b.Labels()[0] == "rules":
			for _, content := range tfhcl.FindBlocksByType(b.Body(), "content") {
				transformRule(content.Body())
			}
		}
	}

	tfhcl.ConvertDynamicBlocksToForExpression(body, "rules")
	// Mixed static and dynamic blocks: ConvertBlocksToAttributeList would overwrite the for-expression,
	// so concat() them, keeping whichever came first in the source first, since rules are an ordered list.
	if attr := body.GetAttribute("rules"); attr != nil && len(tfhcl.FindBlocksByType(body, "rules")) > 0 {
		var objects []hclwrite.Tokens
		for _, b := range tfhcl.FindBlocksByType(body, "rules") {
			objects = append(objects, tfhcl.BuildObjectFromBlock(b))
		}
		static, dynamic := tfhcl.BuildArrayFromObjects(objects), attr.Expr().BuildTokens(nil)
		args := []hclwrite.Tokens{dynamic, static}
		if staticFirst {
			args = []hclwrite.Tokens{static, dynamic}
		}
		body.SetAttributeRaw("rules", hclwrite.TokensForFunctionCall("concat", args...))
		tfhcl.RemoveBlocksByType(body, "rules")
		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary:  "Mixed static and dynamic 'rules' blocks merged via concat()",
			Detail:   "Both static rules blocks and dynamic rules blocks were found. They have been merged into a single attribute using concat(). Rules are an ordered list, so check that the merged order matches the original.",
		})
	} else {
		tfhcl.ConvertBlocksToAttributeList(body, "rules", nil)
	}

	return &transform.TransformResult{Blocks: []*hclwrite.Block{block}}, nil
}

// firstRulesBlock returns the index in body.Blocks() of the first static or dynamic rules block.
func firstRulesBlock(body *hclwrite.Body) int {
	for i, b := range body.Blocks() {
		if b.Type() == "rules" || (b.Type() == "dynamic" && len(b.Labels()) == 1 && b.Labels()[0] == "rules") {
			return i
		}
	}
	return -1
}

func transformRule(rule *hclwrite.Body) {
	tfhcl.RenameAttribute(rule, "provider", "cloud_connector_rules_provider")
	tfhcl.ConvertSingleBlockToAttribute(rule, "parameters", "parameters")
}
