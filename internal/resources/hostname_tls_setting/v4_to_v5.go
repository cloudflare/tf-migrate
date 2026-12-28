package hostname_tls_setting

import (
	"fmt"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

const resourceType = "cloudflare_hostname_tls_setting"

// V4ToV5Migrator migrates cloudflare_hostname_tls_setting from v4 to v5.
//
// v4's setting attribute is setting_id in v5. value stays a string in config,
// but v5 stores it as a dynamic value, and the v5 provider's state upgrader
// can't read v4 state for this resource (the bare string value doesn't decode
// as a dynamic, and setting_id would be null). So the config migrates
// automatically, and tf-migrate warns that the state entry has to be removed
// and imported again with the v5 provider.
type V4ToV5Migrator struct{}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}
	internal.RegisterMigrator(resourceType, "v4", "v5", migrator)
	return migrator
}

func (m *V4ToV5Migrator) GetResourceType() string {
	return resourceType
}

func (m *V4ToV5Migrator) CanHandle(rt string) bool {
	return rt == resourceType
}

func (m *V4ToV5Migrator) Preprocess(content string) string {
	return content
}

// GetResourceRename implements the ResourceRenamer interface. The name is unchanged.
func (m *V4ToV5Migrator) GetResourceRename() ([]string, string) {
	return []string{resourceType}, resourceType
}

// GetAttributeRenames rewrites references to .setting in other resources,
// outputs, and locals. TransformConfig renames it inside the block.
func (m *V4ToV5Migrator) GetAttributeRenames() []transform.AttributeRename {
	return []transform.AttributeRename{
		{ResourceType: resourceType, OldAttribute: "setting", NewAttribute: "setting_id"},
	}
}

// GetInvalidAttributeReferences flags references to .id, which still exists in
// v5 but means something else.
func (m *V4ToV5Migrator) GetInvalidAttributeReferences() []transform.InvalidAttributeReference {
	return []transform.InvalidAttributeReference{
		{ResourceType: resourceType, Attribute: "id", ReviewOnly: true,
			Suggestion: "In v5, id is the setting name (for example min_tls_version), not v4's checksum of the zone, hostname, and setting, so it isn't unique across hostnames. Check that expressions reading .id still work."},
	}
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	body := block.Body()
	tfhcl.RenameAttribute(body, "setting", "setting_id")

	name := tfhcl.GetResourceName(block)
	importID := fmt.Sprintf("%s/%s/%s",
		literalOr(body, "zone_id", "<zone_id>"),
		literalOr(body, "setting_id", "<setting_id>"),
		literalOr(body, "hostname", "<hostname>"))

	repeatHint := ""
	switch {
	case body.GetAttribute("for_each") != nil:
		repeatHint = "     This resource uses for_each: give the import block the same for_each\n" +
			"     and import each instance (to = " + resourceType + "." + name + "[each.key]).\n"
	case body.GetAttribute("count") != nil:
		repeatHint = "     This resource uses count: add one import block per instance, each with\n" +
			"     its own ID (to = " + resourceType + "." + name + "[0], then [1], and so on).\n"
	}

	ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
		Severity: hcl.DiagWarning,
		Summary:  fmt.Sprintf("Action required: re-import %s.%s with the v5 provider", resourceType, name),
		Detail: "The v5 provider can't upgrade v4 state for " + resourceType + ", so the next plan fails\n" +
			"until the state entry is replaced. The setting in Cloudflare doesn't change.\n\n" +
			"  1. Remove the v4 state entry without destroying it:\n" +
			"       terraform state rm '" + resourceType + "." + name + "'\n" +
			"     If state rm isn't available, comment out the resource and apply this\n" +
			"     with the v4 provider, then delete it and restore the resource:\n" +
			"       removed {\n" +
			"         from = " + resourceType + "." + name + "\n" +
			"         lifecycle {\n" +
			"           destroy = false\n" +
			"         }\n" +
			"       }\n" +
			"  2. Import it with the v5 provider (ID format <zone_id>/<setting_id>/<hostname>):\n" +
			"       import {\n" +
			"         to = " + resourceType + "." + name + "\n" +
			"         id = \"" + importID + "\"\n" +
			"       }\n" +
			repeatHint +
			"\nFile: " + ctx.FilePath,
	})

	return &transform.TransformResult{Blocks: []*hclwrite.Block{block}}, nil
}

// literalOr returns the attribute's string literal, or placeholder when the
// attribute is missing or an expression.
func literalOr(body *hclwrite.Body, attrName, placeholder string) string {
	if attr := body.GetAttribute(attrName); attr != nil {
		if s, ok := tfhcl.JoinQuotedLiteral(attr.Expr().BuildTokens(nil)); ok && s != "" {
			return s
		}
	}
	return placeholder
}
