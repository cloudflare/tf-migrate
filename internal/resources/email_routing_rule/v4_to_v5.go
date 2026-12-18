package email_routing_rule

import (
	"fmt"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

// V4ToV5Migrator also handles cloudflare_email_routing_catch_all: its matcher
// and action blocks change in the same way.
type V4ToV5Migrator struct{}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}
	internal.RegisterMigrator("cloudflare_email_routing_rule", "v4", "v5", migrator)
	internal.RegisterMigrator("cloudflare_email_routing_catch_all", "v4", "v5", migrator)
	return migrator
}

func (m *V4ToV5Migrator) GetResourceType() string {
	return "cloudflare_email_routing_rule"
}

func (m *V4ToV5Migrator) CanHandle(resourceType string) bool {
	return resourceType == "cloudflare_email_routing_rule" || resourceType == "cloudflare_email_routing_catch_all"
}

func (m *V4ToV5Migrator) Preprocess(content string) string {
	return content
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	body := block.Body()

	// v4: repeated matcher {} and action {} blocks
	// v5: matchers = [{ ... }] and actions = [{ ... }]
	for _, rename := range [][2]string{{"matcher", "matchers"}, {"action", "actions"}} {
		blockType, attrName := rename[0], rename[1]

		// A dynamic block stays when it cannot be converted, when it is mixed
		// with static blocks, or when it is not the only one for this type.
		var reason string
		if dynBlock := tfhcl.FindDynamicBlockFor(body, blockType); dynBlock == nil {
			tfhcl.ConvertBlocksToAttributeList(body, blockType, nil)
		} else if len(tfhcl.FindBlocksByType(body, blockType)) > 0 {
			reason = fmt.Sprintf("the resource also has static %q blocks, which were left in place too", blockType)
		} else if ok, why := tfhcl.ConvertDynamicBlockToForList(body, dynBlock, blockType); !ok {
			reason = why
		} else if tfhcl.HasDynamicBlockFor(body, blockType) {
			reason = fmt.Sprintf("the resource has more than one dynamic %q block; the first became %q, the rest were left in place", blockType, attrName)
		}
		tfhcl.RenameAttribute(body, blockType, attrName)

		if reason != "" {
			ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
				Severity: hcl.DiagWarning,
				Summary: fmt.Sprintf("Dynamic block not migrated on %s.%s",
					tfhcl.GetResourceType(block), tfhcl.GetResourceName(block)),
				Detail: fmt.Sprintf(
					"A dynamic %q block could not be converted automatically: %s.\n\n"+
						"v5 expects the list attribute %q rather than repeated blocks, so "+
						"the configuration will not validate until it is rewritten by hand, "+
						"for example:\n\n"+
						"  %s = [for k, v in <for_each> : {\n"+
						"    type = v.type\n"+
						"  }]",
					blockType, reason, attrName, attrName),
			})
		}
	}

	return &transform.TransformResult{
		Blocks:         []*hclwrite.Block{block},
		RemoveOriginal: false,
	}, nil
}
