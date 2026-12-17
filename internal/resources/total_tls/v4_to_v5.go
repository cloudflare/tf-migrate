package total_tls

import (
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
)

const resourceType = "cloudflare_total_tls"

// V4ToV5Migrator migrates cloudflare_total_tls from v4 to v5.
//
// v5 keeps the resource name and every v4 attribute (zone_id, enabled,
// certificate_authority) with the same types. It adds a computed
// validity_period and accepts "ssl_com" as a certificate authority, neither of
// which needs a config change. The v5 provider's state upgrader passes v4
// state through unchanged. The migrator is registered so configs using the
// resource aren't reported as unsupported.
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

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	return &transform.TransformResult{Blocks: []*hclwrite.Block{block}}, nil
}
