package zero_trust_dns_location

import (
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

const (
	legacyType = "cloudflare_teams_location"
	v5Type     = "cloudflare_zero_trust_dns_location"
)

// endpointTypes are the four nested endpoint blocks. v4 dereferences all four
// whenever endpoints is set, and v5 requires all four inside endpoints.
var endpointTypes = []string{"ipv4", "ipv6", "doh", "dot"}

// computedOnly lists attributes v4 allowed in config (or that can only be
// computed) that v5 rejects in config.
var computedOnly = []string{
	"anonymized_logs_enabled",
	"dns_destination_ipv6_block_id",
	"doh_subdomain",
	"ip",
	"ipv4_destination",
	"ipv4_destination_backup",
}

// V4ToV5Migrator migrates cloudflare_teams_location and
// cloudflare_zero_trust_dns_location to v5.
//
// v5 turns networks, endpoints, and the ipv4/ipv6/doh/dot endpoint blocks into
// attributes, and drops the computed attributes that v4 allowed in config.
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

// GetInvalidAttributeReferences flags cross-file references that v5 no longer
// supports or whose path changes.
func (m *V4ToV5Migrator) GetInvalidAttributeReferences() []transform.InvalidAttributeReference {
	return []transform.InvalidAttributeReference{
		{ResourceType: v5Type, Attribute: "anonymized_logs_enabled",
			Suggestion: "v5 removed anonymized_logs_enabled from cloudflare_zero_trust_dns_location. Remove the reference."},
		{ResourceType: v5Type, Attribute: "endpoints", ReviewOnly: true,
			Suggestion: "In v5, endpoints and each of ipv4, ipv6, doh, and dot are single objects, not one-element lists. Drop the [0] indexes, for example .endpoints.doh.enabled instead of .endpoints[0].doh[0].enabled."},
	}
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	originalType := tfhcl.GetResourceType(block)
	resourceName := tfhcl.GetResourceName(block)
	body := block.Body()

	var problems []string
	if problem := networksProblem(body); problem != "" {
		problems = append(problems, problem)
	} else {
		convertNetworks(body)
	}

	if problem := endpointsProblem(body); problem != "" {
		problems = append(problems, problem)
	} else if endpoints := tfhcl.FindBlockByType(body, "endpoints"); endpoints != nil {
		epBody := endpoints.Body()
		var missing []string
		for _, name := range endpointTypes {
			sub := tfhcl.FindBlockByType(epBody, name)
			if sub == nil {
				missing = append(missing, name)
				continue
			}
			convertNetworks(sub.Body())
			// authentication_enabled was computed-only in v4 and is gone in v5. require_token
			// stays: v5 accepts it on doh and dot, and dropping it could weaken auth.
			tfhcl.RemoveAttributes(sub.Body(), "authentication_enabled")
			tfhcl.ConvertSingleBlockToAttribute(epBody, name, name)
		}
		tfhcl.ConvertSingleBlockToAttribute(body, "endpoints", "endpoints")
		if len(missing) > 0 {
			ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
				Severity: hcl.DiagWarning,
				Summary:  fmt.Sprintf("Action required: add missing endpoints to %s.%s", v5Type, resourceName),
				Detail: fmt.Sprintf(`v5 requires ipv4, ipv6, doh, and dot inside endpoints. This resource is missing %v.
Add each one with the setting the location has today, for example:

  endpoints = {
    ipv6 = { enabled = false }
    ...
  }`, missing),
			})
		}
	}

	if len(problems) > 0 {
		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary:  fmt.Sprintf("Action required: rewrite dynamic blocks on %s.%s", v5Type, resourceName),
			Detail: fmt.Sprintf(`These blocks can't be converted automatically: %s.
They're left in place, but v5 expects attributes, so the configuration won't
validate until you rewrite them. Keep require_token where it's set. For example:

  endpoints = {
    doh = { enabled = var.doh_enabled, require_token = true }
    ...
  }

File: %s`, strings.Join(problems, "; "), ctx.FilePath),
		})
	}

	tfhcl.RemoveAttributes(body, computedOnly...)
	tfhcl.RenameResourceType(block, legacyType, v5Type)

	blocks := []*hclwrite.Block{block}
	if originalType == legacyType {
		blocks = append(blocks, tfhcl.CreateMovedBlock(legacyType+"."+resourceName, v5Type+"."+resourceName))
	}
	return &transform.TransformResult{Blocks: blocks, RemoveOriginal: true}, nil
}

// endpointsProblem says why endpoints can't be converted, or returns "". A
// dynamic endpoint can't become an object attribute without knowing whether it
// generates zero blocks or one, and dropping it would lose require_token.
func endpointsProblem(body *hclwrite.Body) string {
	if tfhcl.HasDynamicBlockFor(body, "endpoints") {
		return `endpoints is a dynamic block`
	}
	endpoints := tfhcl.FindBlockByType(body, "endpoints")
	if endpoints == nil {
		return ""
	}
	for _, name := range endpointTypes {
		if tfhcl.HasDynamicBlockFor(endpoints.Body(), name) {
			return fmt.Sprintf("%s inside endpoints is a dynamic block", name)
		}
		if sub := tfhcl.FindBlockByType(endpoints.Body(), name); sub != nil {
			if problem := networksProblem(sub.Body()); problem != "" {
				return fmt.Sprintf("%s (inside endpoints.%s)", problem, name)
			}
		}
	}
	return ""
}

// networksProblem says why a dynamic networks block can't be converted, or returns "".
func networksProblem(body *hclwrite.Body) string {
	for _, b := range dynamicNetworks(body) {
		if _, ok, reason := tfhcl.BuildDynamicForListTokens(b, "networks"); !ok {
			return "networks: " + reason
		}
	}
	return ""
}

func dynamicNetworks(body *hclwrite.Body) []*hclwrite.Block {
	var found []*hclwrite.Block
	for _, b := range tfhcl.FindBlocksByType(body, "dynamic") {
		if len(b.Labels()) > 0 && b.Labels()[0] == "networks" {
			found = append(found, b)
		}
	}
	return found
}

// convertNetworks turns networks { network = ... } blocks, static or dynamic,
// into a networks list attribute, joined with concat() when there are both or
// several dynamic ones. v4 also accepted the attribute form, which v5 keeps as
// is. Call networksProblem first.
func convertNetworks(body *hclwrite.Body) {
	var lists []hclwrite.Tokens
	for _, b := range dynamicNetworks(body) {
		tokens, _, _ := tfhcl.BuildDynamicForListTokens(b, "networks")
		lists = append(lists, tokens)
		body.RemoveBlock(b)
	}
	switch len(lists) {
	case 0:
		tfhcl.ConvertBlocksToAttributeList(body, "networks", nil)
		return
	case 1:
		body.SetAttributeRaw("networks", lists[0])
	default:
		body.SetAttributeRaw("networks", tfhcl.BuildConcatExpression(lists))
	}
	tfhcl.MergeStaticBlocksIntoAttribute(body, "networks", body.GetAttribute("networks").Expr().BuildTokens(nil))
}
