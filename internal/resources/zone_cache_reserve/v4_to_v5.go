package zone_cache_reserve

import (
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

const resourceType = "cloudflare_zone_cache_reserve"

// V4ToV5Migrator migrates cloudflare_zone_cache_reserve from v4 to v5.
//
// v4 takes a required bool, enabled. v5 replaces it with value, a string that
// accepts "on" or "off" and defaults to "off". The v5 provider's state
// upgrader drops the old enabled key and the next refresh reads value from the
// API, so only config needs to change.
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

// GetInvalidAttributeReferences flags cross-file .enabled references. A plain
// rename to .value would type-check as a string where callers expect a bool.
func (m *V4ToV5Migrator) GetInvalidAttributeReferences() []transform.InvalidAttributeReference {
	return []transform.InvalidAttributeReference{
		{
			ResourceType: resourceType,
			Attribute:    "enabled",
			Suggestion:   `v5 replaces the enabled bool with value, a string set to "on" or "off". Replace .enabled with (.value == "on").`,
		},
	}
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	body := block.Body()
	attr := body.GetAttribute("enabled")
	if attr == nil {
		// enabled is required in v4, so this config was already invalid; leave it be.
		return &transform.TransformResult{Blocks: []*hclwrite.Block{block}}, nil
	}

	if enabled, ok := tfhcl.ExtractBoolFromAttribute(attr); ok {
		value := "off"
		if enabled {
			value = "on"
		}
		body.RemoveAttribute("enabled")
		tfhcl.SetAttribute(body, "value", value)
	} else {
		expr := strings.TrimSpace(string(attr.Expr().BuildTokens(nil).Bytes()))
		body.RemoveAttribute("enabled")
		if err := tfhcl.SetAttributeFromExpressionString(body, "value", fmt.Sprintf(`(%s) ? "on" : "off"`, expr)); err != nil {
			return nil, fmt.Errorf("converting enabled expression for %s.%s: %w", resourceType, tfhcl.GetResourceName(block), err)
		}
	}

	return &transform.TransformResult{Blocks: []*hclwrite.Block{block}}, nil
}
