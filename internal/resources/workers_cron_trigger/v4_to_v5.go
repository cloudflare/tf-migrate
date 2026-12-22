package workers_cron_trigger

import (
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

const (
	legacyType = "cloudflare_worker_cron_trigger"
	v5Type     = "cloudflare_workers_cron_trigger"
)

// V4ToV5Migrator migrates cloudflare_worker_cron_trigger and
// cloudflare_workers_cron_trigger to v5.
//
// v4 schedules is a set of cron strings; v5 schedules is a list of objects
// with a cron field. The singular v4 name is dropped in v5, so it's renamed
// with a moved {} block.
type V4ToV5Migrator struct{}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}
	internal.RegisterMigrator(legacyType, "v4", "v5", migrator)
	internal.RegisterMigrator(v5Type, "v4", "v5", migrator)
	return migrator
}

func (m *V4ToV5Migrator) GetResourceType() string          { return v5Type }
func (m *V4ToV5Migrator) CanHandle(t string) bool          { return t == legacyType || t == v5Type }
func (m *V4ToV5Migrator) Preprocess(content string) string { return content }

// GetResourceRename implements the ResourceRenamer interface.
func (m *V4ToV5Migrator) GetResourceRename() ([]string, string) {
	return []string{legacyType, v5Type}, v5Type
}

// GetInvalidAttributeReferences flags cross-file .schedules references, whose
// entries change from strings to { cron } objects.
func (m *V4ToV5Migrator) GetInvalidAttributeReferences() []transform.InvalidAttributeReference {
	return []transform.InvalidAttributeReference{
		{ResourceType: v5Type, Attribute: "schedules", ReviewOnly: true,
			Suggestion: "In v5, schedules contains { cron } objects, not strings. Read the cron expression with .cron, for example [for s in <resource>.schedules : s.cron]."},
	}
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	originalType := tfhcl.GetResourceType(block)
	resourceName := tfhcl.GetResourceName(block)
	body := block.Body()

	if attr := body.GetAttribute("schedules"); attr != nil {
		expr, err := convertSchedules(attr)
		if err != nil {
			return nil, fmt.Errorf("%s.%s schedules: %w", originalType, resourceName, err)
		}
		if err := tfhcl.SetAttributeFromExpressionString(body, "schedules", expr); err != nil {
			return nil, fmt.Errorf("%s.%s schedules: %w", originalType, resourceName, err)
		}
	}

	tfhcl.RenameResourceType(block, legacyType, v5Type)

	blocks := []*hclwrite.Block{block}
	if originalType == legacyType {
		blocks = append(blocks, tfhcl.CreateMovedBlock(legacyType+"."+resourceName, v5Type+"."+resourceName))
	}
	return &transform.TransformResult{Blocks: blocks, RemoveOriginal: true}, nil
}

// convertSchedules wraps each cron string in a { cron = ... } object. Literal
// lists are rewritten element by element; any other expression (a variable,
// a function call, a for expression) is wrapped in a for expression.
func convertSchedules(attr *hclwrite.Attribute) (string, error) {
	src := []byte(strings.TrimSpace(string(attr.Expr().BuildTokens(nil).Bytes())))
	parsed, diags := hclsyntax.ParseExpression(src, "", hcl.InitialPos)
	if diags.HasErrors() {
		return "", diags
	}
	tuple, ok := parsed.(*hclsyntax.TupleConsExpr)
	if !ok {
		return fmt.Sprintf("[for schedule in %s : { cron = schedule }]", src), nil
	}
	items := make([]string, 0, len(tuple.Exprs))
	for _, e := range tuple.Exprs {
		items = append(items, "{ cron = "+string(e.Range().SliceBytes(src))+" }")
	}
	if len(items) == 0 {
		return "[]", nil
	}
	return "[\n" + strings.Join(items, ",\n") + "\n]", nil
}
