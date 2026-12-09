package zero_trust_access_short_lived_certificate

import (
	"fmt"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

const (
	legacyType = "cloudflare_access_ca_certificate"
	v5Type     = "cloudflare_zero_trust_access_short_lived_certificate"
)

// V4ToV5Migrator migrates cloudflare_access_ca_certificate and
// cloudflare_zero_trust_access_short_lived_certificate to v5.
//
// The only config change is application_id -> app_id. The v5 provider's
// UpgradeState rewrites the attribute in state, and its MoveState handles the
// cloudflare_access_ca_certificate rename, so a moved {} block is enough.
type V4ToV5Migrator struct{}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}
	internal.RegisterMigrator(legacyType, "v4", "v5", migrator)
	internal.RegisterMigrator(v5Type, "v4", "v5", migrator)
	return migrator
}

func (m *V4ToV5Migrator) GetResourceType() string {
	return v5Type
}

func (m *V4ToV5Migrator) CanHandle(resourceType string) bool {
	return resourceType == legacyType || resourceType == v5Type
}

func (m *V4ToV5Migrator) Preprocess(content string) string {
	return content
}

// GetResourceRename implements the ResourceRenamer interface.
func (m *V4ToV5Migrator) GetResourceRename() ([]string, string) {
	return []string{legacyType, v5Type}, v5Type
}

// GetAttributeRenames rewrites cross-file .application_id references. Resource
// renames run first, so only the v5 type name is needed here.
func (m *V4ToV5Migrator) GetAttributeRenames() []transform.AttributeRename {
	return []transform.AttributeRename{
		{ResourceType: v5Type, OldAttribute: "application_id", NewAttribute: "app_id"},
	}
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	originalType := tfhcl.GetResourceType(block)
	resourceName := tfhcl.GetResourceName(block)

	tfhcl.RenameResourceType(block, legacyType, v5Type)
	tfhcl.RenameAttribute(block.Body(), "application_id", "app_id")

	// Providers before v5.22.0 don't upgrade application_id in state, so app_id
	// looks like a change that forces replacement, which issues a new CA key.
	ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
		Severity: hcl.DiagWarning,
		Summary:  fmt.Sprintf("Action required: use provider v5.22.0 or later for %s.%s", v5Type, resourceName),
		Detail: `Cloudflare provider versions before v5.22.0 can't upgrade this resource's v4 state.
On those versions the plan replaces the certificate, which issues a new CA public key and
breaks SSH for every host that trusts the old one. Check that your plan shows no replacement
for this resource before you apply.`,
	})

	blocks := []*hclwrite.Block{block}
	if originalType == legacyType {
		blocks = append(blocks, tfhcl.CreateMovedBlock(legacyType+"."+resourceName, v5Type+"."+resourceName))
	}

	return &transform.TransformResult{Blocks: blocks, RemoveOriginal: true}, nil
}
