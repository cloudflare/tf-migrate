package argo

import (
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

// V4ToV5Migrator handles migration of Argo resources from v4 to v5
// The v4 cloudflare_argo resource is split into two separate resources in v5:
// - cloudflare_argo_smart_routing
// - cloudflare_argo_tiered_caching
type V4ToV5Migrator struct {
	// tieredCaching records each cloudflare_argo_tiered_caching this migrator
	// generates, so global postprocessing can drop it when a v4
	// cloudflare_tiered_cache in the same module manages the same zone.
	tieredCaching transform.TieredCachingLog
}

// ImportTieredCachingSummary is the summary of the warning for the
// cloudflare_argo_tiered_caching import block generated from a cloudflare_argo
// that sets both smart_routing and tiered_caching. The %s is the
// cloudflare_argo name.
const ImportTieredCachingSummary = "Action required: import tiered caching resource for cloudflare_argo.%s"

// TakeTieredCachingRecords implements transform.TieredCachingRecorder.
func (m *V4ToV5Migrator) TakeTieredCachingRecords() []transform.TieredCachingRecord {
	return m.tieredCaching.Take()
}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}
	internal.RegisterMigrator("cloudflare_argo", "v4", "v5", migrator)
	return migrator
}

func (m *V4ToV5Migrator) GetResourceType() string {
	// Returns empty string because this resource routes to TWO different types based on attribute presence:
	// - smart_routing attribute → cloudflare_argo_smart_routing (via moved blocks in TransformConfig)
	// - tiered_caching attribute → cloudflare_argo_tiered_caching (via moved blocks in TransformConfig)
	// The actual type is determined dynamically in TransformConfig based on configuration attributes.
	return ""
}

func (m *V4ToV5Migrator) CanHandle(resourceType string) bool {
	return resourceType == "cloudflare_argo"
}

func (m *V4ToV5Migrator) Preprocess(content string) string {
	return content
}

// GetResourceRename implements the ResourceRenamer interface
// Argo is special - it splits into multiple resources (argo_smart_routing, argo_tiered_caching)
// We use the old name for both to indicate it doesn't have a 1:1 rename
func (m *V4ToV5Migrator) GetResourceRename() ([]string, string) {
	return []string{"cloudflare_argo"}, "cloudflare_argo"
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	body := block.Body()
	resourceName := tfhcl.GetResourceName(block)

	// Check which attributes exist
	smartRoutingAttr := body.GetAttribute("smart_routing")
	tieredCachingAttr := body.GetAttribute("tiered_caching")

	var newBlocks []*hclwrite.Block
	if smartRoutingAttr == nil && tieredCachingAttr == nil {
		// Neither smart_routing or tiered_caching - Default to smart_routing with value = off
		newBlocks = append(newBlocks, m.createSmartRoutingBlock(block, resourceName, true)...)
	} else if smartRoutingAttr != nil && tieredCachingAttr != nil {
		// Both smart_routing and tiered_caching.
		// smart_routing gets a moved block (primary resource, state carries over).
		// tiered_caching is a brand-new resource with no existing state entry —
		// the user must import the existing zone setting before applying.
		tieredName := resourceName + "_tiered"
		newBlocks = append(newBlocks, m.createSmartRoutingBlock(block, resourceName, true)...)
		newBlocks = append(newBlocks, m.createTieredCachingBlock(block, tieredName, false)...)

		// The import id is the zone ID, so reuse the zone_id expression as is.
		// A var.* reference stays resolvable when tf-migrate moves the import
		// block out of a module (var.* is replaced by the module argument).
		zoneID := "<zone_id>"
		var importBlock *hclwrite.Block
		if zoneAttr := body.GetAttribute("zone_id"); zoneAttr != nil {
			idTokens := zoneAttr.Expr().BuildTokens(nil)
			zoneID = strings.TrimSpace(string(idTokens.Bytes()))
			importBlock = tfhcl.CreateImportBlockWithTokens("cloudflare_argo_tiered_caching", tieredName, idTokens)
		} else {
			importBlock = tfhcl.CreateImportBlock("cloudflare_argo_tiered_caching", tieredName, zoneID)
		}
		newBlocks = append(newBlocks, importBlock)
		m.tieredCaching.Record(ctx, block, tieredName, transform.AttributeText(body, "tiered_caching"), resourceName, false)

		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary:  fmt.Sprintf(ImportTieredCachingSummary, resourceName),
			// Subject lets global postprocessing drop this warning when it
			// removes the generated resource as a duplicate.
			Subject: &hcl.Range{Filename: ctx.FilePath},
			Detail: fmt.Sprintf(`The cloudflare_argo resource has been split into two separate resources in v5:
  - cloudflare_argo_smart_routing.%s (migrated via moved block — no action needed)
  - cloudflare_argo_tiered_caching.%s (NEW — import block generated)

An import {} block has been added in:
  %s

Before running terraform apply, verify the import block in that file:

  import {
    to = cloudflare_argo_tiered_caching.%s
    id = %s
  }`, resourceName, tieredName, ctx.FilePath, tieredName, zoneID),
		})
	} else if smartRoutingAttr != nil {
		// Only smart_routing
		newBlocks = append(newBlocks, m.createSmartRoutingBlock(block, resourceName, true)...)
	} else {
		// Only tiered_caching
		newBlocks = append(newBlocks, m.createTieredCachingBlock(block, resourceName, true)...)
		m.tieredCaching.Record(ctx, block, resourceName, transform.AttributeText(body, "tiered_caching"), resourceName, true)
	}

	return &transform.TransformResult{
		Blocks:         newBlocks,
		RemoveOriginal: true,
	}, nil
}

func (m *V4ToV5Migrator) createSmartRoutingBlock(originalBlock *hclwrite.Block, resourceName string, includeMovedBlock bool) []*hclwrite.Block {
	newBlocks := make([]*hclwrite.Block, 0)

	newBlock := tfhcl.CreateDerivedBlock(originalBlock, "cloudflare_argo_smart_routing", resourceName, tfhcl.AttributeTransform{
		Copy:              []string{"zone_id"},
		Rename:            map[string]string{"smart_routing": "value"},
		CopyMetaArguments: true,
	})

	tfhcl.EnsureAttribute(newBlock.Body(), "value", "off")

	newBlocks = append(newBlocks, newBlock)

	if includeMovedBlock {
		movedBlock := m.createMovedBlock(tfhcl.GetResourceName(originalBlock), resourceName, "cloudflare_argo", "cloudflare_argo_smart_routing")
		newBlocks = append(newBlocks, movedBlock)
	}

	return newBlocks
}

func (m *V4ToV5Migrator) createTieredCachingBlock(originalBlock *hclwrite.Block, resourceName string, includeMovedBlock bool) []*hclwrite.Block {
	newBlocks := make([]*hclwrite.Block, 0)

	newBlock := tfhcl.CreateDerivedBlock(originalBlock, "cloudflare_argo_tiered_caching", resourceName, tfhcl.AttributeTransform{
		Copy:              []string{"zone_id"},
		Rename:            map[string]string{"tiered_caching": "value"},
		CopyMetaArguments: true,
	})
	newBlocks = append(newBlocks, newBlock)

	if includeMovedBlock {
		movedBlock := m.createMovedBlock(tfhcl.GetResourceName(originalBlock), resourceName, "cloudflare_argo", "cloudflare_argo_tiered_caching")
		newBlocks = append(newBlocks, movedBlock)
	}

	return newBlocks
}

// createMovedBlock creates a moved block for state migration tracking
func (m *V4ToV5Migrator) createMovedBlock(fromName, toName, fromType, toType string) *hclwrite.Block {
	from := fmt.Sprintf("%s.%s", fromType, fromName)
	to := fmt.Sprintf("%s.%s", toType, toName)
	return tfhcl.CreateMovedBlock(from, to)
}
