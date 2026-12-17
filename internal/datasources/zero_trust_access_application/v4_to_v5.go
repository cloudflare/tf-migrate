package zero_trust_access_application

import (
	"fmt"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

const (
	v4Type = "cloudflare_access_application"
	v5Type = "cloudflare_zero_trust_access_application"
)

// V4ToV5Migrator handles the cloudflare_zero_trust_access_application data
// source (v4 also: cloudflare_access_application).
//
// v4 looked the application up by exactly one of name or domain, comparing
// strings for equality. v5 takes app_id or a filter, and name and domain are
// read-only. The lookup moves into the filter, with exact = true so the API
// compares whole strings as v4 did:
//
//	data "cloudflare_zero_trust_access_application" "app" {
//	  account_id = var.account_id
//	  filter = {
//	    exact = true
//	    name  = "My App"
//	  }
//	}
//
// v4 took the first match; v5 fails unless exactly one application matches,
// so duplicate names now fail at plan time instead of picking one. Every v4
// attribute (id, name, domain, aud, account_id, zone_id) exists in v5 under
// the same name, so references only need the type rename.
type V4ToV5Migrator struct{}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}
	internal.RegisterMigrator("data."+v4Type, "v4", "v5", migrator)
	internal.RegisterMigrator("data."+v5Type, "v4", "v5", migrator)
	return migrator
}

func (m *V4ToV5Migrator) GetResourceType() string {
	return v5Type
}

func (m *V4ToV5Migrator) CanHandle(resourceType string) bool {
	return resourceType == "data."+v4Type || resourceType == "data."+v5Type
}

func (m *V4ToV5Migrator) Preprocess(content string) string {
	return content
}

// GetResourceRename renames references to the deprecated v4 name.
func (m *V4ToV5Migrator) GetResourceRename() ([]string, string) {
	return []string{"data." + v4Type, "data." + v5Type}, "data." + v5Type
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	tfhcl.RenameResourceType(block, v4Type, v5Type)
	body := block.Body()

	if body.GetAttribute("app_id") != nil || body.GetAttribute("filter") != nil {
		return &transform.TransformResult{Blocks: []*hclwrite.Block{block}}, nil
	}

	fields := map[string]hclwrite.Tokens{}
	for _, name := range []string{"name", "domain"} {
		if attr := body.GetAttribute(name); attr != nil {
			fields[name] = attr.Expr().BuildTokens(nil)
			body.RemoveAttribute(name)
		}
	}
	if len(fields) > 0 {
		fields["exact"] = hclwrite.TokensForValue(cty.True)
		tfhcl.CreateNestedAttributeFromFields(body, "filter", fields)

		name := ""
		if labels := block.Labels(); len(labels) >= 2 {
			name = labels[1]
		}
		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: transform.DiagInfo,
			Summary: fmt.Sprintf("Lookup must match exactly one application: data.%s.%s",
				v5Type, name),
			Detail: "v4 used the first Access application that matched the name or domain. " +
				"v5 fails at plan time unless exactly one application matches the filter. " +
				"If several applications share this name or domain, look the application up " +
				"with app_id instead.",
		})
	}

	return &transform.TransformResult{Blocks: []*hclwrite.Block{block}}, nil
}
