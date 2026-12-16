package email_routing_settings

import (
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

type V4ToV5Migrator struct{}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}
	internal.RegisterMigrator("cloudflare_email_routing_settings", "v4", "v5", migrator)
	return migrator
}

func (m *V4ToV5Migrator) GetResourceType() string {
	return "cloudflare_email_routing_settings"
}

func (m *V4ToV5Migrator) CanHandle(resourceType string) bool {
	return resourceType == "cloudflare_email_routing_settings"
}

func (m *V4ToV5Migrator) Preprocess(content string) string {
	return content
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	body := block.Body()

	// The resource enables Email Routing on create in v4 and in v5, so only a
	// value other than the literal `true` asks for something v5 cannot express.
	if attr := body.GetAttribute("enabled"); attr != nil {
		if value := strings.TrimSpace(string(attr.Expr().BuildTokens(nil).Bytes())); value != "true" {
			ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
				Severity: hcl.DiagWarning,
				Summary: fmt.Sprintf(
					"Action required: cloudflare_email_routing_settings.%s enables Email Routing",
					tfhcl.GetResourceName(block)),
				Detail: fmt.Sprintf(
					"The v4 configuration set `enabled = %s`. In v5, `enabled` is read-only, "+
						"so tf-migrate removed it.\n\n"+
						"Creating this resource enables Email Routing for the zone, and "+
						"destroying it disables Email Routing. If Email Routing must stay "+
						"disabled, remove this resource from the configuration.",
					value),
			})
		}
	}

	// Both attributes are read-only in v5.
	tfhcl.RemoveAttributes(body, "enabled", "skip_wizard")

	return &transform.TransformResult{
		Blocks:         []*hclwrite.Block{block},
		RemoveOriginal: false,
	}, nil
}
