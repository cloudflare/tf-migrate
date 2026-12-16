package workers_custom_domain

import (
	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
	"github.com/hashicorp/hcl/v2/hclwrite"
)

const (
	legacyType = "cloudflare_worker_domain"
	aliasType  = "cloudflare_workers_domain"
	v5Type     = "cloudflare_workers_custom_domain"
)

// V4ToV5Migrator migrates cloudflare_worker_domain and its v4 alias
// cloudflare_workers_domain to cloudflare_workers_custom_domain. Both v4 names
// share one schema, and v5 drops both, so each is renamed with a moved {} block.
type V4ToV5Migrator struct{}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}
	internal.RegisterMigrator(legacyType, "v4", "v5", migrator)
	internal.RegisterMigrator(aliasType, "v4", "v5", migrator)
	return migrator
}

func (m *V4ToV5Migrator) GetResourceType() string {
	return v5Type
}

func (m *V4ToV5Migrator) CanHandle(resourceType string) bool {
	return resourceType == legacyType || resourceType == aliasType
}

func (m *V4ToV5Migrator) Preprocess(content string) string {
	return content
}

// GetResourceRename implements the ResourceRenamer interface.
func (m *V4ToV5Migrator) GetResourceRename() ([]string, string) {
	return []string{legacyType, aliasType}, v5Type
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	originalType := tfhcl.GetResourceType(block)
	resourceName := tfhcl.GetResourceName(block)

	tfhcl.RenameResourceType(block, originalType, v5Type)
	movedBlock := tfhcl.CreateMovedBlock(originalType+"."+resourceName, v5Type+"."+resourceName)

	return &transform.TransformResult{
		Blocks:         []*hclwrite.Block{block, movedBlock},
		RemoveOriginal: true,
	}, nil
}
