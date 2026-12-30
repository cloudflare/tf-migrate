package zero_trust_tunnel_cloudflared

import (
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

// V4ToV5Migrator handles migration of zero trust tunnel cloudflared resources from v4 to v5
type V4ToV5Migrator struct{}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}
	// Register BOTH v4 resource names:
	//   - cloudflare_tunnel: the original v4 name (requires type rename + moved block)
	//   - cloudflare_zero_trust_tunnel_cloudflared: the preferred v4 name (in-place attr updates only)
	internal.RegisterMigrator("cloudflare_tunnel", "v4", "v5", migrator)
	internal.RegisterMigrator("cloudflare_zero_trust_tunnel_cloudflared", "v4", "v5", migrator)
	return migrator
}

func (m *V4ToV5Migrator) GetResourceType() string {
	// Return the NEW (v5) resource name
	return "cloudflare_zero_trust_tunnel_cloudflared"
}

func (m *V4ToV5Migrator) CanHandle(resourceType string) bool {
	// Handle both the deprecated name and the preferred v4 name
	return resourceType == "cloudflare_tunnel" || resourceType == "cloudflare_zero_trust_tunnel_cloudflared"
}

func (m *V4ToV5Migrator) Preprocess(content string) string {
	// No preprocessing needed - HCL parser can handle all transformations
	return content
}

// GetResourceRename implements the ResourceRenamer interface
// This allows the migration tool to collect all resource renames and apply them globally
func (m *V4ToV5Migrator) GetResourceRename() ([]string, string) {
	return []string{"cloudflare_tunnel", "cloudflare_zero_trust_tunnel_cloudflared"}, "cloudflare_zero_trust_tunnel_cloudflared"
}

// GetAttributeRenames implements the AttributeRenamer interface. v5 has no cname
// attribute; its v4 value was always the tunnel ID plus a fixed suffix.
func (m *V4ToV5Migrator) GetAttributeRenames() []transform.AttributeRename {
	return []transform.AttributeRename{{
		ResourceType: "cloudflare_zero_trust_tunnel_cloudflared",
		OldAttribute: "cname",
		NewAttribute: "id",
		Suffix:       ".cfargotunnel.com",
	}}
}

// GetComputedAttributeMappings implements the ComputedAttributeMapper interface
// This enables cross-file reference updates for computed attributes that change names.
//
// Two entries are required because this resource has two v4 type names:
//   - cloudflare_tunnel: the deprecated v4 name — also renamed by the resource-type rename pass
//   - cloudflare_zero_trust_tunnel_cloudflared: the preferred v4 name — NOT renamed (type stays the
//     same), so its cross-file .secret references must be caught here explicitly.
//
// Without the second entry, any file that already used the preferred v4 name and references
// <resource>.<name>.secret will keep the stale attribute name after migration.
func (m *V4ToV5Migrator) GetComputedAttributeMappings() []transform.ComputedAttributeMapping {
	return []transform.ComputedAttributeMapping{
		{
			// Resources that were using the deprecated cloudflare_tunnel name.
			OldResourceType: "cloudflare_tunnel",
			OldAttribute:    "secret",
			NewResourceType: "cloudflare_zero_trust_tunnel_cloudflared",
			NewAttribute:    "tunnel_secret",
		},
		{
			// Resources already using the preferred v4 / v5 type name.
			// Their own `secret` attribute is renamed by TransformConfig, but cross-file
			// references such as cloudflare_zero_trust_tunnel_cloudflared.<name>.secret
			// in non-Cloudflare resources (e.g. vault_generic_secret) are only fixed here.
			OldResourceType: "cloudflare_zero_trust_tunnel_cloudflared",
			OldAttribute:    "secret",
			NewResourceType: "cloudflare_zero_trust_tunnel_cloudflared",
			NewAttribute:    "tunnel_secret",
		},
	}
}

// GetAttributeDataSources implements the AttributeDataSourceMapper interface. v5
// moved the tunnel token from the resource to a data source.
func (m *V4ToV5Migrator) GetAttributeDataSources() []transform.AttributeDataSource {
	return []transform.AttributeDataSource{{
		ResourceType:        "cloudflare_zero_trust_tunnel_cloudflared",
		Attribute:           "tunnel_token",
		DataSource:          "cloudflare_zero_trust_tunnel_cloudflared_token",
		DataSourceAttribute: "token",
		Arguments:           [][2]string{{"account_id", "account_id"}, {"tunnel_id", "id"}},
		Note: `Terraform reads the token on every plan, so the API token that runs the plan needs
  a permission that allows it, such as "Cloudflare Tunnel Write". Without it the plan
  fails, where v4 left tunnel_token empty.`,
	}}
}

// GetInvalidAttributeReferences implements the InvalidAttributeReferenceDetector
// interface. It declares attributes that are not valid on
// cloudflare_zero_trust_tunnel_cloudflared in v5 but may appear in cross-file
// references left over from user configs written against either the v4 or v5
// provider. The postprocessor will emit a DiagWarning for each match found.
func (m *V4ToV5Migrator) GetInvalidAttributeReferences() []transform.InvalidAttributeReference {
	guidance := `v5 has no 'tunnel_token' attribute on cloudflare_zero_trust_tunnel_cloudflared.
  Read the token from a data source instead:

    data "cloudflare_zero_trust_tunnel_cloudflared_token" "<name>" {
      account_id = cloudflare_zero_trust_tunnel_cloudflared.<name>.account_id
      tunnel_id  = cloudflare_zero_trust_tunnel_cloudflared.<name>.id
    }

  Then use data.cloudflare_zero_trust_tunnel_cloudflared_token.<name>.token.

  Don't use tunnel_secret. It's a different value, and cloudflared doesn't accept
  it as a token.`

	return []transform.InvalidAttributeReference{
		{
			ResourceType: "cloudflare_zero_trust_tunnel_cloudflared",
			Attribute:    "tunnel_token",
			Suggestion:   guidance,
		},
		{
			// GetAttributeRenames rewrites every form except a splat.
			ResourceType: "cloudflare_zero_trust_tunnel_cloudflared",
			Attribute:    "cname",
			Suggestion: `v5 has no 'cname' attribute. It was the tunnel ID plus a fixed suffix, so build it
  from the ID. Don't use 'name', which is the tunnel's display name:

    "${cloudflare_zero_trust_tunnel_cloudflared.<name>.id}.cfargotunnel.com"

  For every instance of a tunnel that uses count or for_each:

    [for t in cloudflare_zero_trust_tunnel_cloudflared.<name> : "${t.id}.cfargotunnel.com"]`,
		},
	}
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	resourceType := tfhcl.GetResourceType(block)
	resourceName := tfhcl.GetResourceName(block)

	body := block.Body()

	if resourceType == "cloudflare_zero_trust_tunnel_cloudflared" {
		// Already the correct resource type in v4 — just update attributes in-place.
		// No moved block needed since the type name doesn't change.
		tfhcl.RenameAttribute(body, "secret", "tunnel_secret")
		return &transform.TransformResult{
			Blocks:         []*hclwrite.Block{block},
			RemoveOriginal: false,
		}, nil
	}

	// resourceType == "cloudflare_tunnel": rename type and generate moved block.
	tfhcl.RenameResourceType(block, "cloudflare_tunnel", "cloudflare_zero_trust_tunnel_cloudflared")

	// Rename attribute: secret → tunnel_secret
	tfhcl.RenameAttribute(body, "secret", "tunnel_secret")

	// Deliberately do not synthesize config_src when it is absent.
	// v5 declares config_src as Optional+Computed with Default "local", so the
	// absent case is already handled by the provider. Writing the attribute
	// explicitly arms RequiresReplaceIfConfigured(), which forces replacement of
	// the tunnel (and its configuration) for any remotely-managed tunnel whose
	// real value is "cloudflare". See BUGS-2158.

	// Generate moved block using the original (pre-rename) resource type.
	// This allows Terraform to use the provider's MoveState hook with SourceSchema to decode
	// the old state entry, eliminating the need for tf-migrate to rename the type in state.
	from := "cloudflare_tunnel." + resourceName
	to := "cloudflare_zero_trust_tunnel_cloudflared." + resourceName
	movedBlock := tfhcl.CreateMovedBlock(from, to)

	return &transform.TransformResult{
		Blocks:         []*hclwrite.Block{block, movedBlock},
		RemoveOriginal: true,
	}, nil
}
