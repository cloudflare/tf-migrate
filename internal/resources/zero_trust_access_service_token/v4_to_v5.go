package zero_trust_access_service_token

import (
	"fmt"
	"strings"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

type V4ToV5Migrator struct {
}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}

	// Deprecated v4 Name
	internal.RegisterMigrator("cloudflare_access_service_token", "v4", "v5", migrator)
	internal.RegisterMigrator("cloudflare_zero_trust_access_service_token", "v4", "v5", migrator)

	return migrator
}

func (m *V4ToV5Migrator) GetResourceType() string {
	return "cloudflare_zero_trust_access_service_token"
}

func (m *V4ToV5Migrator) CanHandle(resourceType string) bool {
	// Handle both the current name and the deprecated v4 name
	return resourceType == "cloudflare_access_service_token" || resourceType == "cloudflare_zero_trust_access_service_token"
}

func (m *V4ToV5Migrator) Preprocess(content string) string {
	return content
}

// GetResourceRename implements the ResourceRenamer interface
// This allows the migration tool to collect all resource renames and apply them globally
func (m *V4ToV5Migrator) GetResourceRename() ([]string, string) {
	return []string{"cloudflare_access_service_token", "cloudflare_zero_trust_access_service_token"}, "cloudflare_zero_trust_access_service_token"
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	// Capture original type at the START
	originalResourceType := tfhcl.GetResourceType(block)
	resourceName := tfhcl.GetResourceName(block)

	if originalResourceType == "cloudflare_access_service_token" {
		tfhcl.RenameResourceType(block, "cloudflare_access_service_token", "cloudflare_zero_trust_access_service_token")
	}

	body := block.Body()

	// Remove deprecated field: min_days_for_renewal. v4 refreshed the token
	// during refresh when it expired within that many days; v5 has no
	// equivalent, so a token with a finite duration now just expires.
	if attr := body.GetAttribute("min_days_for_renewal"); attr != nil {
		value := strings.TrimSpace(string(attr.Expr().BuildTokens(nil).Bytes()))
		duration := tfhcl.ExtractStringFromAttribute(body.GetAttribute("duration"))
		if value != "0" && duration != "forever" {
			ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
				Severity: hcl.DiagWarning,
				Summary: fmt.Sprintf(
					"min_days_for_renewal removed from cloudflare_zero_trust_access_service_token.%s: the token is no longer renewed", resourceName),
				Detail: fmt.Sprintf("In v4, min_days_for_renewal = %s made Terraform refresh the token "+
					"when it was within that many days of expires_at. v5 has no such setting, "+
					"so the token expires at expires_at and clients using it stop working.\n\n"+
					"To keep it valid, set duration = \"forever\", or renew it outside Terraform "+
					"(POST .../access/service_tokens/<id>/refresh) before it expires.", value),
			})
		}
		body.RemoveAttribute("min_days_for_renewal")
	}

	// v4 kept the duration of the token when the config left it out (optional and
	// computed). v5 defaults it to 8760h, so the first apply resets any other value.
	if !isSet(body.GetAttribute("duration")) && !ignoresDuration(body) {
		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary: fmt.Sprintf(
				"Action required: check duration on cloudflare_zero_trust_access_service_token.%s", resourceName),
			Detail: "duration isn't set. v4 kept the duration the token already had, but v5 defaults it to 8760h (one year). " +
				"If this token uses a different duration, the v5 apply resets it, and a token that never expired " +
				"stops working after a year.\n\n" +
				"Look up the current value in state or in the Zero Trust dashboard. If it isn't 8760h, set it before you apply, " +
				"for example duration = \"forever\".",
		})
	}

	// Generate moved block only if resource type was renamed
	_, newType := m.GetResourceRename()
	if originalResourceType != newType {
		from := originalResourceType + "." + resourceName
		to := newType + "." + resourceName
		movedBlock := tfhcl.CreateMovedBlock(from, to)

		return &transform.TransformResult{
			Blocks:         []*hclwrite.Block{block, movedBlock},
			RemoveOriginal: true,
		}, nil
	}

	return &transform.TransformResult{
		Blocks:         []*hclwrite.Block{block},
		RemoveOriginal: false,
	}, nil
}

// isSet reports whether attr is in the config with a value other than a literal null.
func isSet(attr *hclwrite.Attribute) bool {
	return attr != nil && strings.TrimSpace(string(attr.Expr().BuildTokens(nil).Bytes())) != "null"
}

// ignoresDuration reports whether lifecycle.ignore_changes covers duration.
// Terraform then keeps the value from state, so the v5 default has no effect.
func ignoresDuration(body *hclwrite.Body) bool {
	lifecycle := tfhcl.FindBlockByType(body, "lifecycle")
	if lifecycle == nil {
		return false
	}
	attr := lifecycle.Body().GetAttribute("ignore_changes")
	if attr == nil {
		return false
	}
	for _, tok := range attr.Expr().BuildTokens(nil) {
		// Terraform also accepts the older quoted form, ignore_changes = ["duration"].
		if tok.Type != hclsyntax.TokenIdent && tok.Type != hclsyntax.TokenQuotedLit {
			continue
		}
		if name := string(tok.Bytes); name == "all" || name == "duration" {
			return true
		}
	}
	return false
}
