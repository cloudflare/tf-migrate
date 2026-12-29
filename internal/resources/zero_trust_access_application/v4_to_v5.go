package zero_trust_access_application

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

type V4ToV5Migrator struct {
}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}

	// v4 had both cloudflare_access_application and cloudflare_zero_trust_access_application
	internal.RegisterMigrator("cloudflare_access_application", "v4", "v5", migrator)
	internal.RegisterMigrator("cloudflare_zero_trust_access_application", "v4", "v5", migrator)

	return migrator
}

func (m *V4ToV5Migrator) GetResourceType() string {
	return "cloudflare_zero_trust_access_application"
}

func (m *V4ToV5Migrator) CanHandle(resourceType string) bool {
	return resourceType == "cloudflare_access_application" ||
		resourceType == "cloudflare_zero_trust_access_application"
}

// GetAttributeRenames drops the [0] index from references to saas_app,
// scim_config, cors_headers, and landing_page_design, which were blocks in v4
// and are single nested attributes in v5. A reference like
// saas_app[0].auth_type would otherwise fail after migration.
//
// shortcut: only top-level blocks are unwrapped; a reference through a nested
// block (saas_app[0].refresh_token_options[0]) keeps its inner index. Extend
// the reference finder to nested paths if those show up.
func (m *V4ToV5Migrator) GetAttributeRenames() []transform.AttributeRename {
	const v5Type = "cloudflare_zero_trust_access_application"
	return []transform.AttributeRename{
		{ResourceType: v5Type, OldAttribute: "saas_app", NewAttribute: "saas_app", DropIndex: true},
		{ResourceType: v5Type, OldAttribute: "scim_config", NewAttribute: "scim_config", DropIndex: true},
		{ResourceType: v5Type, OldAttribute: "cors_headers", NewAttribute: "cors_headers", DropIndex: true},
		{ResourceType: v5Type, OldAttribute: "landing_page_design", NewAttribute: "landing_page_design", DropIndex: true},
	}
}

// GetResourceRename implements the ResourceRenamer interface
func (m *V4ToV5Migrator) GetResourceRename() ([]string, string) {
	return []string{"cloudflare_access_application", "cloudflare_zero_trust_access_application"}, "cloudflare_zero_trust_access_application"
}

func (m *V4ToV5Migrator) Preprocess(content string) string {
	return content
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	// Get the resource name/type before renaming (for moved block generation)
	originalResourceType := tfhcl.GetResourceType(block)
	resourceName := tfhcl.GetResourceName(block)

	// Track if we need to generate a moved block
	var movedBlock *hclwrite.Block

	// Rename resource type if it's the old name
	if originalResourceType == "cloudflare_access_application" {
		tfhcl.RenameResourceType(block, "cloudflare_access_application", "cloudflare_zero_trust_access_application")

		// Generate moved block for state migration
		_, newType := m.GetResourceRename()
		from := originalResourceType + "." + resourceName
		to := newType + "." + resourceName
		movedBlock = tfhcl.CreateMovedBlock(from, to)
	}

	body := block.Body()

	// v4 import IDs are <account_id>/<app_id>, so an imported application has
	// account_id in state even when the config names only a zone (account_id
	// is computed in v4). The v5 state upgrade keeps it, and a config without
	// it plans account_id -> null, which replaces the application. tf-migrate
	// can't see state, so ask the user to check.
	if body.GetAttribute("zone_id") != nil && body.GetAttribute("account_id") == nil {
		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary:  fmt.Sprintf("Action required: check account_id in state for cloudflare_zero_trust_access_application.%s", resourceName),
			Detail: fmt.Sprintf(`This application's config sets zone_id but not account_id. If its v4 state also
has account_id (for example, because it was imported with an <account_id>/<app_id>
ID), v4 managed it at the account level, and v5 plans to replace it: the application
gets a new AUD, and every service that validates the old one loses access.

Before you upgrade, run this with the v4 provider:

  terraform state show %s.%s

If the output has account_id, add account_id with that value next to zone_id in this
resource. The plan then keeps the application in place.`, originalResourceType, resourceName),
		})
	}

	// V4 has type default = "self_hosted", default to this value if type is not specified in V4 config
	tfhcl.EnsureAttribute(body, "type", "self_hosted")

	// Get the application type for type-gated attribute filtering
	appType := tfhcl.ExtractStringFromAttribute(body.GetAttribute("type"))

	// V5 changed the default for http_only_cookie_attribute from false to true
	// Explicitly set to false to maintain v4 behavior when not specified
	// Only applicable for types: self_hosted, ssh, vnc, rdp, mcp_portal
	if appType == "self_hosted" || appType == "ssh" || appType == "vnc" || appType == "rdp" || appType == "mcp_portal" {
		tfhcl.EnsureAttribute(body, "http_only_cookie_attribute", false)
	}

	// Strip type-gated attributes that are invalid for the application type
	m.stripInvalidTypeGatedAttributes(body, appType)

	// Strip saas_app block only when we can confirm the type is a known non-SaaS literal.
	// Using an allowlist (rather than a denylist) ensures we never strip saas_app when
	// the type is a variable reference or local (e.g. type = var.app_type), where
	// ExtractStringFromAttribute returns a non-empty identifier that is not a saas type
	// but also not a known concrete non-saas type.
	nonSaasLiterals := map[string]bool{
		"self_hosted":  true,
		"ssh":          true,
		"vnc":          true,
		"rdp":          true,
		"bookmark":     true,
		"app_launcher": true,
		"warp":         true,
		"biso":         true,
		"mcp_portal":   true,
	}
	if nonSaasLiterals[appType] {
		tfhcl.RemoveBlocksByType(body, "saas_app")
	}

	tfhcl.RemoveAttributes(body, "domain_type")

	// Remove attributes with default/empty values that v4 provider removes from state
	// This prevents drift when migrating to v5
	removeDefaultValueAttributes(body)

	for _, name := range []string{"cors_headers", "landing_page_design"} {
		if !tfhcl.HasDynamicBlockFor(body, name) {
			tfhcl.ConvertBlocksToAttribute(body, name, name, nil)
		} else if reason := tfhcl.ConvertDynamicBlockToObject(body, name); reason != "" {
			warnDynamicBlock(ctx, resourceName, name, reason, "<condition> ? { ... } : null")
		}
	}
	for _, name := range []string{"destinations", "footer_links"} {
		if !tfhcl.HasDynamicBlockFor(body, name) {
			tfhcl.ConvertBlocksToAttributeList(body, name, nil)
		} else if reason := tfhcl.ConvertDynamicBlocksToNullableList(body, name); reason != "" {
			warnDynamicBlock(ctx, resourceName, name, reason, "[for k, v in <for_each> : { ... }]")
		}
	}

	policiesAttr := body.GetAttribute("policies")
	if policiesAttr != nil && (isObjectListLiteral(policiesAttr) || isPhasedPoliciesList(policiesAttr)) {
		// Already in the v5 shape ([{ id = ..., precedence = ... }]), e.g. a
		// second run over migrated output. Converting again would nest each
		// object inside a new id.
		policiesAttr = nil
	}
	convertedPolicies := policiesAttr != nil && tfhcl.ConvertArrayAttributeToObjectArray(body, "policies", func(element hclwrite.Tokens, index int) map[string]hclwrite.Tokens {
		return map[string]hclwrite.Tokens{
			"id": element,
			"precedence": {
				&hclwrite.Token{
					Type:  hclsyntax.TokenNumberLit,
					Bytes: []byte(strconv.Itoa(index + 1)),
				},
			},
		}
	})
	if policiesAttr != nil && !convertedPolicies && !isEmptyListLiteral(policiesAttr) {
		// Only a plain list literal can be converted element by element. Anything
		// else (a variable, concat(), a for expression) is left as-is, and v5
		// rejects a list of IDs, so say how to convert it by hand.
		expr := strings.TrimSpace(string(policiesAttr.Expr().BuildTokens(nil).Bytes()))
		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary: fmt.Sprintf(
				"Action required: policies not converted on cloudflare_zero_trust_access_application.%s",
				resourceName),
			Detail: fmt.Sprintf(
				"v5 expects policies to be a list of objects with id and precedence. "+
					"The v4 value is not a plain list literal, so it was left unchanged:\n\n"+
					"  policies = %s\n\n"+
					"Convert it by hand, keeping the original order as the precedence:\n\n"+
					"  policies = [for i, id in %s : { id = id, precedence = i + 1 }]",
				expr, expr),
		})
	}

	policiesLocals := m.attachImportedPolicies(ctx, body, resourceName)

	tfhcl.RemoveFunctionWrapper(body, "allowed_idps", "toset")
	tfhcl.RemoveFunctionWrapper(body, "custom_pages", "toset")
	tfhcl.RemoveFunctionWrapper(body, "self_hosted_domains", "toset")

	// Sort self_hosted_domains to match provider ordering and avoid drift
	tfhcl.SortStringArrayAttribute(body, "self_hosted_domains")

	m.transformSaasAppBlock(body)
	m.transformScimConfigBlock(body)
	m.transformTargetCriteriaBlocks(body)

	// Build result blocks
	blocks := []*hclwrite.Block{block}
	if movedBlock != nil {
		blocks = append(blocks, movedBlock)
	}
	if policiesLocals != nil {
		blocks = append(blocks, policiesLocals)
	}

	return &transform.TransformResult{
		Blocks:         blocks,
		RemoveOriginal: len(blocks) > 1, // Remove original if we generated extra blocks
	}, nil
}

// warnDynamicBlock reports a dynamic block that was left in place, and shows
// the attribute v5 expects instead.
func warnDynamicBlock(ctx *transform.Context, resourceName, blockType, reason, example string) {
	ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
		Severity: hcl.DiagWarning,
		Summary:  fmt.Sprintf("dynamic %q not migrated on cloudflare_zero_trust_access_application.%s", blockType, resourceName),
		Detail: fmt.Sprintf("The %s blocks could not be converted automatically: %s.\n\n"+
			"They have been left in place, but v5 expects an attribute, so the configuration will not "+
			"validate until they are rewritten by hand, for example:\n\n  %s = %s", blockType, reason, blockType, example),
	})
}

// stripInvalidTypeGatedAttributes removes attributes that are not valid for the application type.
// Certain attributes are only valid for specific application types in v5.
func (m *V4ToV5Migrator) stripInvalidTypeGatedAttributes(body *hclwrite.Body, appType string) {
	// Define which attributes are valid for which types
	typeGatedAttrs := map[string][]string{
		"http_only_cookie_attribute": {"self_hosted", "ssh", "vnc", "rdp", "mcp_portal"},
		"self_hosted_domains":        {"self_hosted", "ssh", "vnc", "rdp", "mcp_portal"},
		"app_launcher_visible":       {"self_hosted", "ssh", "vnc", "rdp", "saas", "bookmark"},
		"cors_headers":               {"self_hosted"},
		"landing_page_design":        {"app_launcher"},
	}

	// Known application types for validation
	knownTypes := map[string]bool{
		"self_hosted":  true,
		"ssh":          true,
		"vnc":          true,
		"rdp":          true,
		"bookmark":     true,
		"app_launcher": true,
		"warp":         true,
		"biso":         true,
		"saas":         true,
		"mcp_portal":   true,
	}

	// If we can't determine the type (variable reference, etc.), add a warning comment
	if appType == "" || !knownTypes[appType] {
		// Check if any type-gated attributes exist
		hasGatedAttrs := false
		for attr := range typeGatedAttrs {
			if body.GetAttribute(attr) != nil {
				hasGatedAttrs = true
				break
			}
		}
		if hasGatedAttrs {
			tfhcl.AppendWarningComment(body, "Type-gated attributes detected but type could not be determined statically. Please verify that http_only_cookie_attribute, self_hosted_domains, app_launcher_visible, cors_headers, and landing_page_design are valid for your application type.")
		}
		return
	}

	// For known types, strip invalid attributes
	for attr, validTypes := range typeGatedAttrs {
		if body.GetAttribute(attr) == nil {
			continue
		}

		// Check if current type is in valid types list
		isValid := false
		for _, validType := range validTypes {
			if appType == validType {
				isValid = true
				break
			}
		}

		// Remove attribute if not valid for this type
		if !isValid {
			tfhcl.RemoveAttributes(body, attr)
		}
	}
}

// removeDefaultValueAttributes removes attributes that have default/empty values.
// v4 provider removes these from state, so we should remove them from config to avoid drift.
func removeDefaultValueAttributes(body *hclwrite.Body) {
	// Boolean attributes that should be removed if false
	boolAttrs := []string{
		"auto_redirect_to_identity",
		"enable_binding_cookie",
		"options_preflight_bypass",
		"service_auth_401_redirect",
		"skip_interstitial",
	}

	for _, attrName := range boolAttrs {
		if attr := body.GetAttribute(attrName); attr != nil {
			if val, ok := tfhcl.ExtractBoolFromAttribute(attr); ok && !val {
				// Remove if value is explicitly false
				tfhcl.RemoveAttributes(body, attrName)
			}
		}
	}

	// Array attributes that should be removed if empty
	arrayAttrs := []string{"allowed_idps", "tags"}
	for _, attrName := range arrayAttrs {
		if attr := body.GetAttribute(attrName); attr != nil {
			tokens := attr.Expr().BuildTokens(nil)
			// Check if it's an empty array []
			tokenStr := string(tokens.Bytes())
			if strings.TrimSpace(tokenStr) == "[]" {
				tfhcl.RemoveAttributes(body, attrName)
			}
		}
	}
}

// sortStringArrayAttribute sorts a string array attribute alphabetically.
// This is needed when the provider returns arrays in a consistent (sorted) order
// different from the user-specified order, causing drift.
// sortOIDCScopes sorts OIDC scopes according to the OIDC spec ordering.
// The provider orders scopes: openid, profile, email, address, phone,
// offline_access, then others alphabetically.
func sortOIDCScopes(strings []string) {
	// Define canonical OIDC scope order
	scopeOrder := map[string]int{
		"openid":         1,
		"profile":        2,
		"email":          3,
		"address":        4,
		"phone":          5,
		"offline_access": 6,
	}

	sort.SliceStable(strings, func(i, j int) bool {
		orderI, hasI := scopeOrder[strings[i]]
		orderJ, hasJ := scopeOrder[strings[j]]

		// Both have defined order - use it
		if hasI && hasJ {
			return orderI < orderJ
		}
		// Only i has order - it comes first
		if hasI {
			return true
		}
		// Only j has order - it comes first
		if hasJ {
			return false
		}
		// Neither has order - sort alphabetically
		return strings[i] < strings[j]
	})
}

func (m *V4ToV5Migrator) transformSaasAppBlock(body *hclwrite.Body) {
	saasAppBlocks := tfhcl.FindBlocksByType(body, "saas_app")
	if len(saasAppBlocks) == 0 {
		return
	}

	for _, saasAppBlock := range saasAppBlocks {
		saasAppBody := saasAppBlock.Body()

		// Process custom_attribute blocks before converting to list
		customAttrBlocks := tfhcl.FindBlocksByType(saasAppBody, "custom_attribute")
		for _, customAttrBlock := range customAttrBlocks {
			customAttrBody := customAttrBlock.Body()
			// Convert source block
			if sourceBlock := tfhcl.FindBlockByType(customAttrBody, "source"); sourceBlock != nil {
				sourceBody := sourceBlock.Body()
				// Convert source.name_by_idp from map to object array (SAML)
				tfhcl.ConvertMapAttributeToObjectArray(sourceBody, "name_by_idp", func(key hclwrite.Tokens, value hclwrite.Tokens) map[string]hclwrite.Tokens {
					return map[string]hclwrite.Tokens{
						"idp_id":      key,
						"source_name": value,
					}
				})
			}

			tfhcl.ConvertSingleBlockToAttribute(customAttrBody, "source", "source")
		}

		// Process custom_claim blocks before converting to list
		customClaimBlocks := tfhcl.FindBlocksByType(saasAppBody, "custom_claim")
		for _, customClaimBlock := range customClaimBlocks {
			customClaimBody := customClaimBlock.Body()
			// Convert source block to attribute
			// NOTE: For custom_claims (OIDC), name_by_idp stays as a map, so no transformation needed
			tfhcl.ConvertSingleBlockToAttribute(customClaimBody, "source", "source")
		}

		tfhcl.ConvertBlocksToAttributeList(saasAppBody, "custom_attribute", nil)
		tfhcl.RenameAttribute(saasAppBody, "custom_attribute", "custom_attributes")

		tfhcl.ConvertBlocksToAttributeList(saasAppBody, "custom_claim", nil)
		tfhcl.RenameAttribute(saasAppBody, "custom_claim", "custom_claims")

		tfhcl.ConvertSingleBlockToAttribute(saasAppBody, "hybrid_and_implicit_options", "hybrid_and_implicit_options")
		tfhcl.ConvertSingleBlockToAttribute(saasAppBody, "refresh_token_options", "refresh_token_options")

		// Sort scopes array to match provider ordering and avoid drift
		tfhcl.SortStringArrayAttribute(saasAppBody, "scopes", sortOIDCScopes)
	}

	tfhcl.ConvertSingleBlockToAttribute(body, "saas_app", "saas_app")
}

func (m *V4ToV5Migrator) transformScimConfigBlock(body *hclwrite.Body) {
	scimConfigBlocks := tfhcl.FindBlocksByType(body, "scim_config")
	if len(scimConfigBlocks) == 0 {
		return
	}

	for _, scimConfigBlock := range scimConfigBlocks {
		scimConfigBody := scimConfigBlock.Body()

		// Process authentication block
		if authBlock := tfhcl.FindBlockByType(scimConfigBody, "authentication"); authBlock != nil {
			authBody := authBlock.Body()
			// Convert toset() for scopes attribute
			tfhcl.RemoveFunctionWrapper(authBody, "scopes", "toset")
		}

		// Convert authentication block to attribute
		tfhcl.ConvertSingleBlockToAttribute(scimConfigBody, "authentication", "authentication")

		// Process mappings blocks
		mappingsBlocks := tfhcl.FindBlocksByType(scimConfigBody, "mappings")
		for _, mappingBlock := range mappingsBlocks {
			mappingBody := mappingBlock.Body()
			// Convert operations block to attribute
			tfhcl.ConvertSingleBlockToAttribute(mappingBody, "operations", "operations")
		}

		// Convert mappings blocks to list attribute
		tfhcl.ConvertBlocksToAttributeList(scimConfigBody, "mappings", nil)
	}

	// Convert scim_config block to attribute
	tfhcl.ConvertSingleBlockToAttribute(body, "scim_config", "scim_config")
}

func (m *V4ToV5Migrator) transformTargetCriteriaBlocks(body *hclwrite.Body) {
	// Get all target_criteria blocks
	targetCriteriaBlocks := tfhcl.FindBlocksByType(body, "target_criteria")

	// Convert nested target_attributes blocks within each target_criteria block to a map
	for _, tcBlock := range targetCriteriaBlocks {
		tcBody := tcBlock.Body()
		// Convert target_attributes blocks to map attribute
		m.convertTargetAttributesToMap(tcBody)
	}

	// Then convert the outer target_criteria blocks to list attribute
	tfhcl.ConvertBlocksToAttributeList(body, "target_criteria", nil)
}

// convertTargetAttributesToMap converts target_attributes blocks to a map attribute
// where keys are the "name" values and values are the "values" arrays
func (m *V4ToV5Migrator) convertTargetAttributesToMap(body *hclwrite.Body) {
	targetAttrBlocks := tfhcl.FindBlocksByType(body, "target_attributes")
	if len(targetAttrBlocks) == 0 {
		return
	}

	// Build map tokens
	var mapTokens hclwrite.Tokens

	// Opening brace
	mapTokens = append(mapTokens, &hclwrite.Token{
		Type:  hclsyntax.TokenOBrace,
		Bytes: []byte("{"),
	})
	mapTokens = append(mapTokens, &hclwrite.Token{
		Type:  hclsyntax.TokenNewline,
		Bytes: []byte("\n"),
	})

	// Process each target_attributes block
	for _, block := range targetAttrBlocks {
		blockBody := block.Body()

		// Get the name attribute (the map key)
		nameAttr := blockBody.GetAttribute("name")
		if nameAttr == nil {
			continue
		}

		// Get the values attribute (the map value)
		valuesAttr := blockBody.GetAttribute("values")
		if valuesAttr == nil {
			continue
		}

		// Add indentation
		mapTokens = append(mapTokens, &hclwrite.Token{
			Type:  hclsyntax.TokenIdent,
			Bytes: []byte("  "),
		})

		// Add the key (name value as a quoted string)
		nameTokens := nameAttr.Expr().BuildTokens(nil)
		mapTokens = append(mapTokens, nameTokens...)

		// Add equals sign
		mapTokens = append(mapTokens, &hclwrite.Token{
			Type:  hclsyntax.TokenEqual,
			Bytes: []byte(" = "),
		})

		// Add the value (values array)
		valuesTokens := valuesAttr.Expr().BuildTokens(nil)
		mapTokens = append(mapTokens, valuesTokens...)

		// Add newline
		mapTokens = append(mapTokens, &hclwrite.Token{
			Type:  hclsyntax.TokenNewline,
			Bytes: []byte("\n"),
		})
	}

	// Closing brace
	mapTokens = append(mapTokens, &hclwrite.Token{
		Type:  hclsyntax.TokenCBrace,
		Bytes: []byte("}"),
	})

	// Set the map attribute
	body.SetAttributeRaw("target_attributes", mapTokens)

	// Remove the original blocks
	for _, block := range targetAttrBlocks {
		body.RemoveBlock(block)
	}
}

// isEmptyListLiteral reports whether attr is set to [], which needs no
// conversion.
// isObjectListLiteral reports whether attr is a non-empty list literal whose
// elements are all object literals.
func isObjectListLiteral(attr *hclwrite.Attribute) bool {
	expr, diags := hclsyntax.ParseExpression(attr.Expr().BuildTokens(nil).Bytes(), "policies", hcl.InitialPos)
	if diags.HasErrors() {
		return false
	}
	tup, ok := expr.(*hclsyntax.TupleConsExpr)
	if !ok || len(tup.Exprs) == 0 {
		return false
	}
	for _, e := range tup.Exprs {
		if _, ok := e.(*hclsyntax.ObjectConsExpr); !ok {
			return false
		}
	}
	return true
}

func isEmptyListLiteral(attr *hclwrite.Attribute) bool {
	return strings.Join(strings.Fields(string(attr.Expr().BuildTokens(nil).Bytes())), "") == "[]"
}
