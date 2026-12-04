package transform

import (
	"strings"
	"sync"

	"github.com/hashicorp/hcl/v2/hclwrite"
)

// TieredCachingRecord describes a cloudflare_argo_tiered_caching block that a
// migrator generated.
//
// In v4, cloudflare_argo (tiered_caching) and cloudflare_tiered_cache both
// wrote /zones/{zone_id}/argo/tiered_caching, and each v4 resource becomes a
// cloudflare_argo_tiered_caching in v5. A module with both would get two v5
// resources for one zone setting. Global postprocessing uses these records to
// keep only the one derived from cloudflare_tiered_cache.
type TieredCachingRecord struct {
	// File is the ctx.FilePath of the file the block was generated into.
	File string
	// Name is the name label of the generated cloudflare_argo_tiered_caching.
	Name string
	// ZoneID is the zone_id expression, as written.
	ZoneID string
	// Iteration is the count or for_each meta-argument, as written
	// ("for_each = var.zones"), or "" when there is none.
	Iteration string
	// Value is the value expression, as written.
	Value string
	// ArgoName is the name of the v4 cloudflare_argo the block was derived
	// from, or "" when it was derived from a v4 cloudflare_tiered_cache.
	ArgoName string
	// Moved is true when the block takes over the cloudflare_argo state with a
	// moved block, and false when it is imported.
	Moved bool
}

// TieredCachingRecorder is implemented by migrators that generate
// cloudflare_argo_tiered_caching blocks. TakeTieredCachingRecords returns the
// blocks generated since the last call and forgets them, so each run sees only
// its own.
type TieredCachingRecorder interface {
	TakeTieredCachingRecords() []TieredCachingRecord
}

// TieredCachingLog collects TieredCachingRecords. Migrators are shared across
// files, so it is safe for concurrent use.
type TieredCachingLog struct {
	mu      sync.Mutex
	records []TieredCachingRecord
}

// Record adds a record for a cloudflare_argo_tiered_caching block named name,
// generated from the v4 block src into the file being migrated.
func (l *TieredCachingLog) Record(ctx *Context, src *hclwrite.Block, name, value, argoName string, moved bool) {
	body := src.Body()
	r := TieredCachingRecord{
		File:     ctx.FilePath,
		Name:     name,
		ZoneID:   AttributeText(body, "zone_id"),
		Value:    value,
		ArgoName: argoName,
		Moved:    moved,
	}
	for _, meta := range []string{"count", "for_each"} {
		if text := AttributeText(body, meta); text != "" {
			r.Iteration = meta + " = " + text
		}
	}
	l.mu.Lock()
	l.records = append(l.records, r)
	l.mu.Unlock()
}

// Take returns the records added since the last call and forgets them.
func (l *TieredCachingLog) Take() []TieredCachingRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	records := l.records
	l.records = nil
	return records
}

// AttributeText returns the expression of the named attribute as written,
// without surrounding whitespace, or "" when the attribute is not set.
func AttributeText(body *hclwrite.Body, name string) string {
	attr := body.GetAttribute(name)
	if attr == nil {
		return ""
	}
	return strings.TrimSpace(string(attr.Expr().BuildTokens(nil).Bytes()))
}
