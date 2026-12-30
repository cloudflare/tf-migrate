package zero_trust_access_policy

import (
	"bytes"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/accesspolicyphase"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

// V4ToV5Migrator handles migration of Zero Trust Access Policy resources from v4 to v5
type V4ToV5Migrator struct{}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}
	// Register the OLD (v4) resource name: cloudflare_access_policy
	internal.RegisterMigrator("cloudflare_access_policy", "v4", "v5", migrator)
	// Also register the NEW (v5) resource name so already-renamed resources are still processed (BUGS-2006)
	internal.RegisterMigrator("cloudflare_zero_trust_access_policy", "v4", "v5", migrator)
	return migrator
}

func (m *V4ToV5Migrator) GetResourceType() string {
	// Return the NEW (v5) resource name
	return "cloudflare_zero_trust_access_policy"
}

func (m *V4ToV5Migrator) CanHandle(resourceType string) bool {
	// Accept both the OLD (v4) name and the NEW (v5) name.
	// The v5 name is needed when a resource was already renamed (e.g. by a prior
	// partial migration) but its nested blocks were not yet converted (BUGS-2006).
	return resourceType == "cloudflare_access_policy" ||
		resourceType == "cloudflare_zero_trust_access_policy"
}

func (m *V4ToV5Migrator) Preprocess(content string) string {
	// No preprocessing needed for now - all transformations can be done with HCL manipulation
	return content
}

// GetResourceRename implements the ResourceRenamer interface
// This allows the migration tool to collect all resource renames and apply them globally
func (m *V4ToV5Migrator) GetResourceRename() ([]string, string) {
	return []string{"cloudflare_access_policy"}, "cloudflare_zero_trust_access_policy"
}

func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	// Capture original type at the START
	originalResourceType := tfhcl.GetResourceType(block)
	resourceName := tfhcl.GetResourceName(block)

	body := block.Body()

	// Check if this is an application-scoped policy (has application_id)
	// These cannot be automatically migrated - they use a different API endpoint
	// and must be converted to inline policies in cloudflare_zero_trust_access_application
	// Step 4 of the phased migration (see internal/accesspolicyphase): the
	// policy is out of state and reusable, so restore it as a v5 policy and
	// import it by the recorded ID.
	var importBlock, zoneDataBlock *hclwrite.Block
	imported := false
	if IsApplicationScopedPolicy(block) {
		dir := filepath.Dir(ctx.FilePath)
		if p, ok := accesspolicyphase.Find(dir, originalResourceType, resourceName); ok && accesspolicyphase.StateOf(dir) == accesspolicyphase.Frozen {
			imported = true
			// Imports must be in the root module. For a local module the
			// caller's directory gets them (accesspolicyphase.RenderCaller).
			if _, inModule := accesspolicyphase.ModuleOf(dir); !inModule {
				importBlock = newImportBlock(p, "cloudflare_zero_trust_access_policy."+resourceName)
			}
			if p.ZoneID != "" {
				// v5 is account-level. The zone's account comes from a v5
				// data source, not the record, so the record can be deleted
				// once the imports are applied.
				body.SetAttributeRaw("account_id", tokensOf(p.ZoneAccountRef()))
				zoneDataBlock = newZoneDataBlock(p)
			}
		}
	}
	if !imported && IsApplicationScopedPolicy(block) {
		address := originalResourceType + "." + resourceName
		// Generate a removed block for Atlantis-friendly state cleanup
		removedBlock := tfhcl.CreateRemovedBlock(address)

		// Add a prominent warning comment inside the removed block so it is
		// visible in the generated HCL output even if the user ignores the
		// CLI diagnostic.
		tfhcl.AppendWarningComment(removedBlock.Body(),
			"You MUST add a policies = [...] attribute to the parent")
		tfhcl.AppendWarningComment(removedBlock.Body(),
			"cloudflare_zero_trust_access_application resource BEFORE running terraform apply.")
		tfhcl.AppendWarningComment(removedBlock.Body(),
			"Applying without inline policies will detach all policies from the application.")
		tfhcl.AppendWarningComment(removedBlock.Body(),
			"Cloudflare then garbage-collects the orphaned app-scoped policies.")
		tfhcl.AppendWarningComment(removedBlock.Body(),
			"This is NOT recoverable without reconstructing policies from git history or backups.")

		// Keep the complete source in the diff for manual migration, including
		// expressions, conditions, application_id and the original precedence.
		// Line comments also safely preserve heredocs and block comments.
		removedBlock.Body().AppendUnstructuredTokens(commentOriginalPolicy(block))

		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary:  ManualMigrationSummary,
			Detail: fmt.Sprintf(
				"%s  (%s)\n\n"+
					"!! DESTRUCTIVE IF APPLIED WITHOUT CHANGES !!\n"+
					"tf-migrate removes the standalone policy resource and generates a 'removed' block, "+
					"but does NOT add 'policies' to the parent application resource. If you run "+
					"'terraform apply' on this output without first adding the inline 'policies' "+
					"attribute, Terraform will write an empty policies list to the API. This detaches all "+
					"policies from the application and Cloudflare garbage-collects the orphaned "+
					"app-scoped policies. Recovery requires reconstructing policies from git history.\n\n"+
					"The complete original v4 policy is preserved as comments inside its 'removed' block.\n\n"+
					"Manual steps required:\n"+
					"1. Convert the original policy to v5 inline syntax in your application's 'policies' attribute, preserving all conditions and precedence\n"+
					"2. Update any references to the removed standalone policy\n"+
					"3. Run terraform plan and verify no unexpected policy detachments\n"+
					"4. Run terraform apply\n"+
					"5. Remove the 'removed' block after successful apply\n\n"+
					"See: %s",
				address, policySourcePath(ctx), ManualMigrationGuide),
		})
		// Return removed block and remove original resource from config
		return &transform.TransformResult{
			Blocks:         []*hclwrite.Block{removedBlock},
			RemoveOriginal: true,
		}, nil
	}

	// Track if we need to generate a moved block
	var movedBlock *hclwrite.Block

	// 1. Rename resource type: cloudflare_access_policy → cloudflare_zero_trust_access_policy
	// Skip when already v5-named (resource was renamed in a prior migration run).
	if originalResourceType == "cloudflare_access_policy" {
		tfhcl.RenameResourceType(block, "cloudflare_access_policy", "cloudflare_zero_trust_access_policy")

		// Generate moved block for state migration. Not for an imported
		// policy: its v4 state entry was already removed.
		if !imported {
			_, newType := m.GetResourceRename()
			from := originalResourceType + "." + resourceName
			to := newType + "." + resourceName
			movedBlock = tfhcl.CreateMovedBlock(from, to)
		}
	}
	// If already v5-named: no rename, no moved block — just apply attribute conversions below.

	// 2. Simple field operations
	// Remove deprecated fields that are not valid in v5
	tfhcl.RemoveAttributes(body, "application_id", "precedence")

	// Handle zone_id -> account_id conversion.
	// In v4, access policies could be scoped to a zone via zone_id.
	// In v5, all access policies are account-level and require account_id.
	// If the resource has zone_id but no account_id, emit a migration warning
	// because the user must manually supply the correct account_id value.
	hasZoneID := body.GetAttribute("zone_id") != nil
	hasAccountID := body.GetAttribute("account_id") != nil
	if hasZoneID {
		tfhcl.RemoveAttributes(body, "zone_id")
		if !hasAccountID {
			ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
				Severity: hcl.DiagWarning,
				Summary:  "MIGRATION WARNING: zone_id removed, account_id required",
				Detail: fmt.Sprintf(
					"Resource %s.%s used zone_id in v4, but v5 access policies are account-level only "+
						"and require account_id. The zone_id attribute has been removed.\n\n"+
						"You must add the correct account_id to this resource. For example:\n\n"+
						"  account_id = var.cloudflare_account_id\n\n"+
						"Without account_id, terraform validate will fail with:\n"+
						"  Error: Required attribute \"account_id\" not specified\n\n"+
						"See: https://registry.terraform.io/providers/cloudflare/cloudflare/latest/docs/guides/version-5-upgrade#cloudflare_access_policy",
					"cloudflare_zero_trust_access_policy", resourceName),
			})
		}
	}

	// Convert approval_group block to approval_groups attribute array
	// In v4: approval_group { approvals_needed = 1 }
	// In v5: approval_groups = [{ approvals_needed = 1 }]
	tfhcl.ConvertBlocksToArrayAttribute(body, "approval_group", false)
	tfhcl.RenameAttribute(body, "approval_group", "approval_groups")

	// 3. Process connection_rules (MaxItems:1 transformation)
	// First process nested ssh block, then convert parent block
	if connRulesBlock := tfhcl.FindBlockByType(body, "connection_rules"); connRulesBlock != nil {
		connRulesBody := connRulesBlock.Body()
		// Convert ssh block to attribute syntax
		tfhcl.ConvertSingleBlockToAttribute(connRulesBody, "ssh", "ssh")
	}
	// Convert connection_rules block to attribute syntax
	tfhcl.ConvertSingleBlockToAttribute(body, "connection_rules", "connection_rules")

	// 4. Normalize nested condition selector blocks inside include/exclude/require.
	// Convert e.g. include { azure { ... } } -> include { azure = [{ ... }] }
	// before converting include/exclude/require blocks themselves.
	m.normalizeNestedConditionBlocks(body)

	// 5. First convert include/exclude/require blocks to attributes if needed
	m.convertConditionBlocksToAttributes(body)

	// 6. Then process include/exclude/require condition transformations
	// These require complex AST manipulation
	m.transformConditionAttributes(ctx, resourceName, body)

	// 7. Remove empty exclude and require arrays (v5 provider normalizes them to null)
	// Only remove exclude and require, keep include even if empty
	m.removeEmptyConditionArrays(body)

	// Build result blocks
	blocks := []*hclwrite.Block{block}
	if movedBlock != nil {
		blocks = append(blocks, movedBlock)
	}
	if importBlock != nil {
		blocks = append(blocks, importBlock)
	}
	if zoneDataBlock != nil {
		blocks = append(blocks, zoneDataBlock)
	}

	return &transform.TransformResult{
		Blocks:         blocks,
		RemoveOriginal: len(blocks) > 1, // Remove original if we generated a moved, import or data block
	}, nil
}

// normalizeNestedConditionBlocks converts nested condition selector blocks into attribute form
// so they survive include/exclude/require block-to-attribute conversion.
func (m *V4ToV5Migrator) normalizeNestedConditionBlocks(body *hclwrite.Body) {
	conditionNames := []string{"include", "exclude", "require"}
	nestedSelectors := []string{"github", "saml", "oidc", "azure", "okta", "gsuite", "external_evaluation", "auth_context"}

	for _, condName := range conditionNames {
		for _, condBlock := range tfhcl.FindBlocksByType(body, condName) {
			condBody := condBlock.Body()
			for _, nested := range nestedSelectors {
				tfhcl.ConvertBlocksToArrayAttribute(condBody, nested, false)
			}
		}
	}
}

// convertConditionBlocksToAttributes converts include/exclude/require blocks to attribute arrays
// This is what Grit patterns do in the old migration, but we need to handle it here
func (m *V4ToV5Migrator) convertConditionBlocksToAttributes(body *hclwrite.Body) {
	conditionNames := []string{"include", "exclude", "require"}

	for _, condName := range conditionNames {
		// Use the helper to convert blocks to attributes
		// This will convert: include { email = [...] } -> include = [{ email = [...] }]
		tfhcl.ConvertBlocksToArrayAttribute(body, condName, false)
	}
}

// removeEmptyConditionArrays removes empty exclude and require arrays
// The v5 provider normalizes empty arrays to null, so we should omit them
func (m *V4ToV5Migrator) removeEmptyConditionArrays(body *hclwrite.Body) {
	// Only remove exclude and require, keep include even if empty
	conditionsToCheck := []string{"exclude", "require"}

	for _, attrName := range conditionsToCheck {
		attr := body.GetAttribute(attrName)
		if attr == nil {
			continue
		}

		// Parse the attribute expression to check if it's an empty array
		expr := attr.Expr()
		src := hclwrite.Format(expr.BuildTokens(nil).Bytes())

		// Parse as syntax expression
		syntaxExpr, diags := hclsyntax.ParseExpression(src, attrName, hcl.InitialPos)
		if diags.HasErrors() {
			continue
		}

		// Check if it's an empty tuple (array)
		if tup, ok := syntaxExpr.(*hclsyntax.TupleConsExpr); ok {
			if len(tup.Exprs) == 0 {
				// It's an empty array, remove the attribute
				body.RemoveAttribute(attrName)
			}
		}
	}
}

// transformConditionAttributes transforms include/exclude/require attributes
// Handles:
// 1. Boolean attributes (everyone, certificate, any_valid_service_token) -> empty objects
// 2. Array attributes (email, group, ip, email_domain, geo) -> split into multiple objects
// 3. GitHub blocks -> rename to github_organization and expand teams
func (m *V4ToV5Migrator) transformConditionAttributes(ctx *transform.Context, resourceName string, body *hclwrite.Body) {
	conditionAttrs := []string{"include", "exclude", "require"}

	for _, attrName := range conditionAttrs {
		attr := body.GetAttribute(attrName)
		if attr == nil {
			continue
		}

		// Parse the attribute expression
		expr := attr.Expr()
		src := hclwrite.Format(expr.BuildTokens(nil).Bytes())

		// Normalize IP addresses in the source before parsing
		// This ensures single IPs like "192.168.1.1" become "192.168.1.1/32"
		src = []byte(m.normalizeIPsInSource(string(src)))

		// Parse as syntax expression to manipulate
		syntaxExpr, diags := hclsyntax.ParseExpression(src, attrName, hcl.InitialPos)
		if diags.HasErrors() {
			// Can't parse - leave as is
			continue
		}

		// Transform the expression
		transformedExpr := m.transformConditionExpression(syntaxExpr)
		if transformedExpr == nil {
			continue
		}

		// Convert back to tokens and set the attribute
		tokens := m.buildExprTokens(transformedExpr, src)
		setConditionOrWarn(ctx, body, resourceName, attrName, tokens)
	}
}

// setConditionOrWarn writes tokens to attrName unless they contain
// unknownExprMarker. Writing the null would silently change what the rule
// matches, so in that case it leaves the v4 value for validate to reject and
// says why.
func setConditionOrWarn(ctx *transform.Context, body *hclwrite.Body, resourceName, attrName string, tokens hclwrite.Tokens) {
	if bytes.Contains(tokens.Bytes(), []byte(unknownExprMarker)) {
		tfhcl.AppendWarningComment(body, fmt.Sprintf("%s could not be converted automatically; rewrite it in v5 syntax", attrName))
		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary:  "MIGRATION WARNING: access policy condition needs manual migration",
			Detail: fmt.Sprintf("cloudflare_zero_trust_access_policy.%s: tf-migrate could not convert the %s expression, so it is left in v4 shape. Rewrite it in v5 syntax before running terraform plan.",
				resourceName, attrName),
		})
		return
	}
	body.SetAttributeRaw(attrName, tokens)
}

// transformConditionExpression transforms a condition list expression
// Input: [{everyone = true, email = ["a", "b"]}]
// Output: [{everyone = {}}, {email = {email = "a"}}, {email = {email = "b"}}]
//
// When a condition contains variable references that expand to for-expressions,
// the result uses concat() to merge the dynamic and static parts:
// Input: [{geo = local.blocked_countries, email = [local.svc_account]}]
// Output: concat([for v in local.blocked_countries : {geo = {country_code = v}}], [{email = {email = local.svc_account}}])
func (m *V4ToV5Migrator) transformConditionExpression(expr hclsyntax.Expression) hclsyntax.Expression {
	tup, ok := expr.(*hclsyntax.TupleConsExpr)
	if !ok {
		// Not a tuple/array, can't transform
		return nil
	}

	var newExprs []hclsyntax.Expression

	for _, itemExpr := range tup.Exprs {
		obj, ok := itemExpr.(*hclsyntax.ObjectConsExpr)
		if !ok {
			// Keep non-object expressions as-is
			newExprs = append(newExprs, itemExpr)
			continue
		}

		// First, transform booleans in place
		obj = m.transformBooleans(obj)

		// An empty selector list (service_token = []) selects nothing in v4 and
		// has no v5 equivalent, so drop it. A rule left with no selectors at
		// all contributes nothing.
		obj = m.dropEmptySelectorLists(obj)
		if len(obj.Items) == 0 {
			continue
		}

		// Then check if we need to expand arrays or github
		expanded := m.expandObject(obj)
		if len(expanded) > 0 {
			// Object was expanded into multiple objects
			newExprs = append(newExprs, expanded...)
		} else {
			// No expansion needed, keep original object
			newExprs = append(newExprs, obj)
		}
	}

	// Expanded expressions that are ForExpr need concat() to merge with static elements
	hasForExpr := false
	for _, e := range newExprs {
		if _, ok := e.(*hclsyntax.ForExpr); ok {
			hasForExpr = true
			break
		}
	}

	if !hasForExpr {
		// Plain tuple
		return &hclsyntax.TupleConsExpr{
			Exprs:     newExprs,
			SrcRange:  tup.SrcRange,
			OpenRange: tup.OpenRange,
		}
	}

	// Build concat() arguments: group consecutive non-ForExpr elements into
	// tuple literals, and keep ForExpr elements as standalone arguments
	var concatArgs []hclsyntax.Expression
	var staticBuf []hclsyntax.Expression

	flushStatic := func() {
		if len(staticBuf) > 0 {
			concatArgs = append(concatArgs, &hclsyntax.TupleConsExpr{Exprs: staticBuf})
			staticBuf = nil
		}
	}

	for _, e := range newExprs {
		if _, ok := e.(*hclsyntax.ForExpr); ok {
			flushStatic()
			concatArgs = append(concatArgs, e)
		} else {
			staticBuf = append(staticBuf, e)
		}
	}
	flushStatic()

	// If there's only one concat argument, return it directly
	if len(concatArgs) == 1 {
		return concatArgs[0]
	}

	return &hclsyntax.FunctionCallExpr{
		Name: "concat",
		Args: concatArgs,
	}
}

// transformBooleans transforms boolean attributes to empty objects
// everyone = true -> everyone = {}
// certificate = false -> (removed)
func (m *V4ToV5Migrator) transformBooleans(obj *hclsyntax.ObjectConsExpr) *hclsyntax.ObjectConsExpr {
	boolAttrs := map[string]bool{
		"everyone":                true,
		"certificate":             true,
		"any_valid_service_token": true,
	}

	var newItems []hclsyntax.ObjectConsItem

	for _, item := range obj.Items {
		key := m.getKeyString(item.KeyExpr)

		if boolAttrs[key] {
			// Check if it's a boolean literal
			lit, ok := item.ValueExpr.(*hclsyntax.LiteralValueExpr)
			if ok && lit.Val.Type() == cty.Bool {
				if lit.Val.False() {
					// Remove false values
					continue
				}
				// Replace true with empty object
				newItems = append(newItems, hclsyntax.ObjectConsItem{
					KeyExpr:   item.KeyExpr,
					ValueExpr: &hclsyntax.ObjectConsExpr{},
				})
				continue
			}
		}

		// Keep other items as-is
		newItems = append(newItems, item)
	}

	return &hclsyntax.ObjectConsExpr{
		Items:    newItems,
		SrcRange: obj.SrcRange,
	}
}

// expandObject checks if an object needs expansion and returns expanded objects
// Returns nil if no expansion needed
func (m *V4ToV5Migrator) expandObject(obj *hclsyntax.ObjectConsExpr) []hclsyntax.Expression {
	var allExpanded []hclsyntax.Expression
	var remainingItems []hclsyntax.ObjectConsItem

	for _, item := range obj.Items {
		key := m.getKeyString(item.KeyExpr)

		// Handle github specially
		if key == "github" {
			expanded := m.expandGithub(item)
			if len(expanded) > 0 {
				allExpanded = append(allExpanded, expanded...)
				continue
			}
		}

		// Handle nested block selectors converted to list/object syntax
		if key == "saml" || key == "oidc" || key == "external_evaluation" || key == "auth_context" {
			expanded := m.expandNestedSelector(key, key, item, "")
			if len(expanded) > 0 {
				allExpanded = append(allExpanded, expanded...)
				continue
			}
		}

		if key == "azure" {
			expanded := m.expandNestedSelector(key, "azure_ad", item, "id")
			if len(expanded) > 0 {
				allExpanded = append(allExpanded, expanded...)
				continue
			}
		}

		if key == "okta" {
			expanded := m.expandNestedSelector(key, "okta", item, "name")
			if len(expanded) > 0 {
				allExpanded = append(allExpanded, expanded...)
				continue
			}
		}

		if key == "gsuite" {
			expanded := m.expandNestedSelector(key, "gsuite", item, "email")
			if len(expanded) > 0 {
				allExpanded = append(allExpanded, expanded...)
				continue
			}
		}

		if key == "common_names" {
			expanded := m.expandMappedArrayAttribute("common_names", "common_name", "common_name", item)
			if len(expanded) > 0 {
				allExpanded = append(allExpanded, expanded...)
				continue
			}
		}

		// Handle simple array attributes
		expanded := m.expandArrayAttribute(key, item)
		if len(expanded) > 0 {
			allExpanded = append(allExpanded, expanded...)
			continue
		}

		// Keep other attributes as-is
		remainingItems = append(remainingItems, item)
	}

	// If we expanded some attributes, each remaining item becomes its own object
	if len(allExpanded) > 0 {
		for _, item := range remainingItems {
			singleItemObj := &hclsyntax.ObjectConsExpr{
				Items: []hclsyntax.ObjectConsItem{item},
			}
			allExpanded = append(allExpanded, singleItemObj)
		}
		return allExpanded
	}

	// No expansion happened
	return nil
}

func (m *V4ToV5Migrator) expandMappedArrayAttribute(sourceKey, targetKey, innerFieldName string, item hclsyntax.ObjectConsItem) []hclsyntax.Expression {
	_ = sourceKey

	if tup, ok := item.ValueExpr.(*hclsyntax.TupleConsExpr); ok {
		var result []hclsyntax.Expression
		for _, elem := range tup.Exprs {
			newObj := &hclsyntax.ObjectConsExpr{
				Items: []hclsyntax.ObjectConsItem{
					{
						KeyExpr: m.newKeyExpr(targetKey),
						ValueExpr: &hclsyntax.ObjectConsExpr{
							Items: []hclsyntax.ObjectConsItem{
								{
									KeyExpr:   m.newKeyExpr(innerFieldName),
									ValueExpr: elem,
								},
							},
						},
					},
				},
			}
			result = append(result, newObj)
		}
		return result
	}

	if _, ok := item.ValueExpr.(*hclsyntax.ObjectConsExpr); ok {
		return nil
	}

	newObj := &hclsyntax.ObjectConsExpr{
		Items: []hclsyntax.ObjectConsItem{
			{
				KeyExpr: m.newKeyExpr(targetKey),
				ValueExpr: &hclsyntax.ObjectConsExpr{
					Items: []hclsyntax.ObjectConsItem{
						{
							KeyExpr:   m.newKeyExpr(innerFieldName),
							ValueExpr: item.ValueExpr,
						},
					},
				},
			},
		},
	}

	return []hclsyntax.Expression{newObj}
}

// expandArrayAttribute expands array attributes like email, group, ip
// email = ["a", "b"] -> [{email = {email = "a"}}, {email = {email = "b"}}]
// Also handles single string values: common_name = "device" -> {common_name = {common_name = "device"}}
// arraySelectors maps v4 list selectors to the inner field of their v5 object.
var arraySelectors = map[string]string{
	"email":          "email",
	"group":          "id",
	"ip":             "ip",
	"email_domain":   "domain",
	"geo":            "country_code",
	"common_name":    "common_name",
	"auth_method":    "auth_method",
	"login_method":   "id",
	"device_posture": "integration_uid",
	"email_list":     "id",
	"ip_list":        "id",
	"service_token":  "token_id",
}

// dropEmptySelectorLists removes list selectors set to an empty list literal,
// such as service_token = [] or email = [].
func (m *V4ToV5Migrator) dropEmptySelectorLists(obj *hclsyntax.ObjectConsExpr) *hclsyntax.ObjectConsExpr {
	var kept []hclsyntax.ObjectConsItem
	for _, item := range obj.Items {
		if tup, ok := item.ValueExpr.(*hclsyntax.TupleConsExpr); ok && len(tup.Exprs) == 0 {
			if _, isSelector := arraySelectors[m.getKeyString(item.KeyExpr)]; isSelector {
				continue
			}
		}
		kept = append(kept, item)
	}
	if len(kept) == len(obj.Items) {
		return obj
	}
	return &hclsyntax.ObjectConsExpr{Items: kept, SrcRange: obj.SrcRange, OpenRange: obj.OpenRange}
}

func (m *V4ToV5Migrator) expandArrayAttribute(key string, item hclsyntax.ObjectConsItem) []hclsyntax.Expression {
	innerFieldName, isArrayAttr := arraySelectors[key]
	if !isArrayAttr {
		return nil
	}

	// Check if already transformed: if value is an object with a single item matching innerFieldName, skip
	if obj, ok := item.ValueExpr.(*hclsyntax.ObjectConsExpr); ok {
		if len(obj.Items) == 1 {
			itemKey := m.getKeyString(obj.Items[0].KeyExpr)
			if itemKey == innerFieldName {
				// Already transformed, return nil to skip
				return nil
			}
		}
	}

	var result []hclsyntax.Expression

	// Check if the value is a tuple/array
	if tup, ok := item.ValueExpr.(*hclsyntax.TupleConsExpr); ok {
		// Create a new object for each item in the array
		for _, elem := range tup.Exprs {
			// Normalize IP addresses: add /32 suffix if missing
			valueExpr := elem
			if key == "ip" {
				valueExpr = m.normalizeIPExpression(elem)
			}

			newObj := &hclsyntax.ObjectConsExpr{
				Items: []hclsyntax.ObjectConsItem{
					{
						KeyExpr: m.newKeyExpr(key),
						ValueExpr: &hclsyntax.ObjectConsExpr{
							Items: []hclsyntax.ObjectConsItem{
								{
									KeyExpr:   m.newKeyExpr(innerFieldName),
									ValueExpr: valueExpr,
								},
							},
						},
					},
				},
			}
			result = append(result, newObj)
		}
		return result
	}

	// Wrap scalar types directly: common_name = "device" -> {common_name = {common_name = "device"}}
	if m.isScalarExpression(item.ValueExpr) {
		newObj := &hclsyntax.ObjectConsExpr{
			Items: []hclsyntax.ObjectConsItem{
				{
					KeyExpr: m.newKeyExpr(key),
					ValueExpr: &hclsyntax.ObjectConsExpr{
						Items: []hclsyntax.ObjectConsItem{
							{
								KeyExpr:   m.newKeyExpr(innerFieldName),
								ValueExpr: item.ValueExpr,
							},
						},
					},
				},
			},
		}
		return []hclsyntax.Expression{newObj}
	}

	// The value is a non-literal (variable reference, function call, etc.)
	// Emit a for expression: [for v in <expr> : { <key> = { <innerFieldName> = v } }]
	forExpr := m.buildForExpansion(key, innerFieldName, item.ValueExpr)
	return []hclsyntax.Expression{forExpr}
}

// isScalarExpression returns true if the expression is known to produce a single
// scalar value. Variable refs and function calls are ambiguous and thus return false
func (m *V4ToV5Migrator) isScalarExpression(expr hclsyntax.Expression) bool {
	switch e := expr.(type) {
	case *hclsyntax.LiteralValueExpr:
		return true
	case *hclsyntax.TemplateExpr:
		// Template expressions like "prefix-${var.x}" always produce strings
		_ = e
		return true
	default:
		return false
	}
}

// buildForExpansion creates a ForExpr that expands a list variable into condition objects:
//
//	[for v in <collExpr> : { <key> = { <innerField> = v } }]
func (m *V4ToV5Migrator) buildForExpansion(key, innerFieldName string, collExpr hclsyntax.Expression) *hclsyntax.ForExpr {
	iterVar := "v"

	// Build the body expression: { <key> = { <innerField> = v } }
	bodyExpr := &hclsyntax.ObjectConsExpr{
		Items: []hclsyntax.ObjectConsItem{
			{
				KeyExpr: m.newKeyExpr(key),
				ValueExpr: &hclsyntax.ObjectConsExpr{
					Items: []hclsyntax.ObjectConsItem{
						{
							KeyExpr: m.newKeyExpr(innerFieldName),
							ValueExpr: &hclsyntax.ScopeTraversalExpr{
								Traversal: hcl.Traversal{
									hcl.TraverseRoot{Name: iterVar},
								},
							},
						},
					},
				},
			},
		},
	}

	return &hclsyntax.ForExpr{
		ValVar:   iterVar,
		CollExpr: collExpr,
		ValExpr:  bodyExpr,
	}
}

// expandNestedSelector expands nested selector blocks converted to list/object syntax.
// Examples:
//
//	azure = [{id = ["a", "b"], identity_provider_id = "idp"}]
//	-> [{azure_ad = {id = "a", identity_provider_id = "idp"}}, {azure_ad = {id = "b", identity_provider_id = "idp"}}]
//
//	saml = [{attribute_name = "n", attribute_value = "v", identity_provider_id = "idp"}]
//	-> [{saml = {attribute_name = "n", attribute_value = "v", identity_provider_id = "idp"}}]
func (m *V4ToV5Migrator) expandNestedSelector(sourceKey, targetKey string, item hclsyntax.ObjectConsItem, explodeField string) []hclsyntax.Expression {
	var elems []hclsyntax.Expression

	switch v := item.ValueExpr.(type) {
	case *hclsyntax.TupleConsExpr:
		elems = v.Exprs
	case *hclsyntax.ObjectConsExpr:
		elems = []hclsyntax.Expression{v}
	default:
		return nil
	}

	if len(elems) == 0 {
		return nil
	}

	var result []hclsyntax.Expression

	for _, elem := range elems {
		elemObj, ok := elem.(*hclsyntax.ObjectConsExpr)
		if !ok {
			continue
		}

		if explodeField == "" {
			result = append(result, m.wrapSelectorObject(targetKey, elemObj.Items))
			continue
		}

		fieldIdx := -1
		for idx, fieldItem := range elemObj.Items {
			if m.getKeyString(fieldItem.KeyExpr) == explodeField {
				fieldIdx = idx
				break
			}
		}

		if fieldIdx == -1 {
			result = append(result, m.wrapSelectorObject(targetKey, elemObj.Items))
			continue
		}

		explodeExpr := elemObj.Items[fieldIdx].ValueExpr
		tuple, ok := explodeExpr.(*hclsyntax.TupleConsExpr)
		if !ok {
			result = append(result, m.wrapSelectorObject(targetKey, elemObj.Items))
			continue
		}

		for _, explodedValue := range tuple.Exprs {
			clonedItems := make([]hclsyntax.ObjectConsItem, 0, len(elemObj.Items))
			for idx, original := range elemObj.Items {
				if idx == fieldIdx {
					clonedItems = append(clonedItems, hclsyntax.ObjectConsItem{
						KeyExpr:   original.KeyExpr,
						ValueExpr: explodedValue,
					})
					continue
				}
				clonedItems = append(clonedItems, original)
			}
			result = append(result, m.wrapSelectorObject(targetKey, clonedItems))
		}
	}

	if len(result) == 0 {
		_ = sourceKey
		return nil
	}

	return result
}

func (m *V4ToV5Migrator) wrapSelectorObject(selectorKey string, nestedItems []hclsyntax.ObjectConsItem) hclsyntax.Expression {
	return &hclsyntax.ObjectConsExpr{
		Items: []hclsyntax.ObjectConsItem{
			{
				KeyExpr: m.newKeyExpr(selectorKey),
				ValueExpr: &hclsyntax.ObjectConsExpr{
					Items: nestedItems,
				},
			},
		},
	}
}

// expandGithub handles the special case of github blocks
// github = [{name = "org", teams = ["t1", "t2"], identity_provider_id = "id"}]
// -> Multiple github_organization objects, one per team
func (m *V4ToV5Migrator) expandGithub(item hclsyntax.ObjectConsItem) []hclsyntax.Expression {
	// Check if the value is a tuple/array
	tup, ok := item.ValueExpr.(*hclsyntax.TupleConsExpr)
	if !ok {
		return nil
	}

	var result []hclsyntax.Expression

	for _, githubExpr := range tup.Exprs {
		githubObj, ok := githubExpr.(*hclsyntax.ObjectConsExpr)
		if !ok {
			continue
		}

		// Extract fields
		var nameExpr hclsyntax.Expression
		var teamsExpr *hclsyntax.TupleConsExpr
		var identityProviderExpr hclsyntax.Expression
		var otherItems []hclsyntax.ObjectConsItem

		for _, githubItem := range githubObj.Items {
			itemKey := m.getKeyString(githubItem.KeyExpr)
			switch itemKey {
			case "name":
				nameExpr = githubItem.ValueExpr
			case "teams":
				teamsExpr, _ = githubItem.ValueExpr.(*hclsyntax.TupleConsExpr)
			case "identity_provider_id":
				identityProviderExpr = githubItem.ValueExpr
			default:
				otherItems = append(otherItems, githubItem)
			}
		}

		// Expand teams array
		if teamsExpr != nil && len(teamsExpr.Exprs) > 0 {
			for _, teamExpr := range teamsExpr.Exprs {
				items := m.buildGithubOrgItems(nameExpr, teamExpr, identityProviderExpr, otherItems)
				newObj := &hclsyntax.ObjectConsExpr{
					Items: []hclsyntax.ObjectConsItem{
						{
							KeyExpr: m.newKeyExpr("github_organization"),
							ValueExpr: &hclsyntax.ObjectConsExpr{
								Items: items,
							},
						},
					},
				}
				result = append(result, newObj)
			}
		} else {
			// No teams array, create single github_organization
			items := m.buildGithubOrgItems(nameExpr, nil, identityProviderExpr, otherItems)
			newObj := &hclsyntax.ObjectConsExpr{
				Items: []hclsyntax.ObjectConsItem{
					{
						KeyExpr: m.newKeyExpr("github_organization"),
						ValueExpr: &hclsyntax.ObjectConsExpr{
							Items: items,
						},
					},
				},
			}
			result = append(result, newObj)
		}
	}

	return result
}

// buildGithubOrgItems builds the items for a github_organization object
func (m *V4ToV5Migrator) buildGithubOrgItems(nameExpr, teamExpr, identityProviderExpr hclsyntax.Expression, otherItems []hclsyntax.ObjectConsItem) []hclsyntax.ObjectConsItem {
	var items []hclsyntax.ObjectConsItem

	if nameExpr != nil {
		items = append(items, hclsyntax.ObjectConsItem{
			KeyExpr:   m.newKeyExpr("name"),
			ValueExpr: nameExpr,
		})
	}

	if teamExpr != nil {
		items = append(items, hclsyntax.ObjectConsItem{
			KeyExpr:   m.newKeyExpr("team"),
			ValueExpr: teamExpr,
		})
	}

	if identityProviderExpr != nil {
		items = append(items, hclsyntax.ObjectConsItem{
			KeyExpr:   m.newKeyExpr("identity_provider_id"),
			ValueExpr: identityProviderExpr,
		})
	}

	items = append(items, otherItems...)
	return items
}

// Helper functions

// getKeyString extracts the string value from a key expression
func (m *V4ToV5Migrator) getKeyString(keyExpr hclsyntax.Expression) string {
	switch k := keyExpr.(type) {
	case *hclsyntax.ObjectConsKeyExpr:
		if k.ForceNonLiteral {
			return ""
		}
		// Extract the key from the wrapped expression
		if scope, ok := k.Wrapped.(*hclsyntax.ScopeTraversalExpr); ok {
			if len(scope.Traversal) > 0 {
				if root, ok := scope.Traversal[0].(hcl.TraverseRoot); ok {
					return root.Name
				}
			}
		}
	case *hclsyntax.ScopeTraversalExpr:
		if len(k.Traversal) > 0 {
			if root, ok := k.Traversal[0].(hcl.TraverseRoot); ok {
				return root.Name
			}
		}
	}
	// Fallback - try to extract from the range
	return ""
}

// newKeyExpr creates a new key expression for an object item
func (m *V4ToV5Migrator) newKeyExpr(key string) hclsyntax.Expression {
	return &hclsyntax.ObjectConsKeyExpr{
		Wrapped: &hclsyntax.ScopeTraversalExpr{
			Traversal: hcl.Traversal{
				hcl.TraverseRoot{Name: key},
			},
		},
	}
}

// unknownExprMarker is emitted for a synthesized node buildExprTokens can't
// print and has no source for. transformConditionAttributes refuses output
// that contains it rather than writing a silent null.
const unknownExprMarker = "/* UNKNOWN EXPR TYPE */"

// buildExprTokens recursively builds hclwrite tokens from hclsyntax expression.
// src is the source the expression was parsed from; node types without a case
// below are copied from it verbatim.
func (m *V4ToV5Migrator) buildExprTokens(expr hclsyntax.Expression, src []byte) hclwrite.Tokens {
	var tokens hclwrite.Tokens

	// Handle nil
	if expr == nil {
		return tokens
	}

	switch e := expr.(type) {
	case *hclsyntax.TupleConsExpr:
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenOBrack, Bytes: []byte("[")})
		for i, item := range e.Exprs {
			if i > 0 {
				tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenComma, Bytes: []byte(",")})
				tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenNewline, Bytes: []byte("\n")})
			}
			tokens = append(tokens, m.buildExprTokens(item, src)...)
		}
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenCBrack, Bytes: []byte("]")})

	case *hclsyntax.ObjectConsExpr:
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenOBrace, Bytes: []byte("{")})
		for i, item := range e.Items {
			if i > 0 {
				tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenNewline, Bytes: []byte("\n")})
			}
			tokens = append(tokens, m.buildExprTokens(item.KeyExpr, src)...)
			tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenEqual, Bytes: []byte(" = ")})
			tokens = append(tokens, m.buildExprTokens(item.ValueExpr, src)...)
		}
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenCBrace, Bytes: []byte("}")})

	case *hclsyntax.ObjectConsKeyExpr:
		// For object keys, just use the wrapped expression
		if e.ForceNonLiteral {
			tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenOParen, Bytes: []byte("(")})
			tokens = append(tokens, m.buildExprTokens(e.Wrapped, src)...)
			tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenCParen, Bytes: []byte(")")})
		} else {
			tokens = append(tokens, m.buildExprTokens(e.Wrapped, src)...)
		}

	case *hclsyntax.ScopeTraversalExpr:
		// Serialize the full traversal: root.attr[index].attr etc.
		for i, step := range e.Traversal {
			switch t := step.(type) {
			case hcl.TraverseRoot:
				tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(t.Name)})
			case hcl.TraverseAttr:
				tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenDot, Bytes: []byte(".")})
				tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(t.Name)})
			case hcl.TraverseIndex:
				tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenOBrack, Bytes: []byte("[")})
				if t.Key.Type() == cty.String {
					tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenOQuote, Bytes: []byte("\"")})
					tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenQuotedLit, Bytes: []byte(t.Key.AsString())})
					tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenCQuote, Bytes: []byte("\"")})
				} else if t.Key.Type() == cty.Number {
					bf := t.Key.AsBigFloat()
					tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenNumberLit, Bytes: []byte(bf.Text('f', -1))})
				}
				tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenCBrack, Bytes: []byte("]")})
			}
			_ = i
		}

	case *hclsyntax.LiteralValueExpr:
		// Format the literal value with proper token types
		if e.Val.IsNull() {
			tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte("null")})
		} else if e.Val.Type() == cty.String {
			// String literals need to be quoted
			strVal := e.Val.AsString()
			tokens = append(tokens, &hclwrite.Token{
				Type:  hclsyntax.TokenOQuote,
				Bytes: []byte("\""),
			})
			tokens = append(tokens, &hclwrite.Token{
				Type:  hclsyntax.TokenQuotedLit,
				Bytes: []byte(strVal),
			})
			tokens = append(tokens, &hclwrite.Token{
				Type:  hclsyntax.TokenCQuote,
				Bytes: []byte("\""),
			})
		} else if e.Val.Type() == cty.Number {
			bf := e.Val.AsBigFloat()
			tokens = append(tokens, &hclwrite.Token{
				Type:  hclsyntax.TokenNumberLit,
				Bytes: []byte(bf.Text('f', -1)),
			})
		} else if e.Val.Type() == cty.Bool {
			if e.Val.True() {
				tokens = append(tokens, &hclwrite.Token{
					Type:  hclsyntax.TokenIdent,
					Bytes: []byte("true"),
				})
			} else {
				tokens = append(tokens, &hclwrite.Token{
					Type:  hclsyntax.TokenIdent,
					Bytes: []byte("false"),
				})
			}
		} else {
			// Fallback for other types
			tokens = append(tokens, &hclwrite.Token{
				Type:  hclsyntax.TokenIdent,
				Bytes: []byte(e.Val.GoString()),
			})
		}

	case *hclsyntax.TemplateExpr:
		// Handle template expressions (interpolations)
		if len(e.Parts) == 1 {
			// Simple template with just a literal
			tokens = append(tokens, m.buildExprTokens(e.Parts[0], src)...)
		} else {
			// Complex template with interpolations - serialize properly
			// Start the quoted string
			tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenOQuote, Bytes: []byte("\"")})

			for _, part := range e.Parts {
				switch p := part.(type) {
				case *hclsyntax.LiteralValueExpr:
					// Literal string part - add as quoted literal
					if p.Val.Type() == cty.String {
						tokens = append(tokens, &hclwrite.Token{
							Type:  hclsyntax.TokenQuotedLit,
							Bytes: []byte(p.Val.AsString()),
						})
					}
				case *hclsyntax.ScopeTraversalExpr:
					// Interpolation - add ${ ... }
					tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenTemplateInterp, Bytes: []byte("${")})
					// Build the traversal
					for i, part := range p.Traversal {
						switch t := part.(type) {
						case hcl.TraverseRoot:
							tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(t.Name)})
						case hcl.TraverseAttr:
							tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenDot, Bytes: []byte(".")})
							tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(t.Name)})
						case hcl.TraverseIndex:
							tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenOBrack, Bytes: []byte("[")})
							// Handle index key
							if t.Key.Type() == cty.String {
								tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenOQuote, Bytes: []byte("\"")})
								tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenQuotedLit, Bytes: []byte(t.Key.AsString())})
								tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenCQuote, Bytes: []byte("\"")})
							} else if t.Key.Type() == cty.Number {
								bf := t.Key.AsBigFloat()
								tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenNumberLit, Bytes: []byte(bf.String())})
							}
							tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenCBrack, Bytes: []byte("]")})
						}
						_ = i // Suppress unused warning
					}
					tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenTemplateSeqEnd, Bytes: []byte("}")})
				default:
					// Other expression types in templates - try to serialize recursively
					tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenTemplateInterp, Bytes: []byte("${")})
					tokens = append(tokens, m.buildExprTokens(p, src)...)
					tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenTemplateSeqEnd, Bytes: []byte("}")})
				}
			}

			// End the quoted string
			tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenCQuote, Bytes: []byte("\"")})
		}

	case *hclsyntax.RelativeTraversalExpr:
		// Handle relative traversals like each.key, each.value, count.index
		tokens = append(tokens, m.buildExprTokens(e.Source, src)...)
		for _, step := range e.Traversal {
			switch t := step.(type) {
			case hcl.TraverseAttr:
				tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenDot, Bytes: []byte(".")})
				tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(t.Name)})
			case hcl.TraverseIndex:
				tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenOBrack, Bytes: []byte("[")})
				if t.Key.Type() == cty.String {
					tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenOQuote, Bytes: []byte("\"")})
					tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenQuotedLit, Bytes: []byte(t.Key.AsString())})
					tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenCQuote, Bytes: []byte("\"")})
				}
				tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenCBrack, Bytes: []byte("]")})
			}
		}

	case *hclsyntax.IndexExpr:
		// Handle index expressions like resource.name[each.key]
		tokens = append(tokens, m.buildExprTokens(e.Collection, src)...)
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenOBrack, Bytes: []byte("[")})
		tokens = append(tokens, m.buildExprTokens(e.Key, src)...)
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenCBrack, Bytes: []byte("]")})

	case *hclsyntax.FunctionCallExpr:
		// Handle function calls like toset(...), tolist(...), concat(...) etc.
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(e.Name)})
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenOParen, Bytes: []byte("(")})
		for i, arg := range e.Args {
			if i > 0 {
				tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenComma, Bytes: []byte(", ")})
			}
			tokens = append(tokens, m.buildExprTokens(arg, src)...)
		}
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenCParen, Bytes: []byte(")")})

	case *hclsyntax.ForExpr:
		// Handle for expressions: [for k, v in expr : body if cond] and {for k, v in expr : key => body... if cond}
		open, closing := "[", "]"
		if e.KeyExpr != nil {
			open, closing = "{", "}"
		}
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenOBrack, Bytes: []byte(open)})
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte("for")})
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(" ")})
		if e.KeyVar != "" {
			tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(e.KeyVar)})
			tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenComma, Bytes: []byte(", ")})
		}
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(e.ValVar)})
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(" ")})
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte("in")})
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(" ")})
		tokens = append(tokens, m.sourceOrBuiltTokens(e.CollExpr, src)...)
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(" ")})
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenColon, Bytes: []byte(":")})
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(" ")})
		if e.KeyExpr != nil {
			tokens = append(tokens, m.sourceOrBuiltTokens(e.KeyExpr, src)...)
			tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenFatArrow, Bytes: []byte(" => ")})
		}
		tokens = append(tokens, m.sourceOrBuiltTokens(e.ValExpr, src)...)
		if e.Group {
			tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenEllipsis, Bytes: []byte("...")})
		}
		if e.CondExpr != nil {
			tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(" if ")})
			tokens = append(tokens, m.sourceOrBuiltTokens(e.CondExpr, src)...)
		}
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenCBrack, Bytes: []byte(closing)})

	case *hclsyntax.BinaryOpExpr:
		// Operators appear in for expression if clauses, e.g. timecmp(expires, plantimestamp()) > 0
		tokens = append(tokens, m.buildExprTokens(e.LHS, src)...)
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(" " + binaryOperators[e.Op] + " ")})
		tokens = append(tokens, m.buildExprTokens(e.RHS, src)...)

	case *hclsyntax.UnaryOpExpr:
		op := "!"
		if e.Op == hclsyntax.OpNegate {
			op = "-"
		}
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte(op)})
		tokens = append(tokens, m.buildExprTokens(e.Val, src)...)

	case *hclsyntax.ParenthesesExpr:
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenOParen, Bytes: []byte("(")})
		tokens = append(tokens, m.buildExprTokens(e.Expression, src)...)
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenCParen, Bytes: []byte(")")})

	case *hclsyntax.ConditionalExpr:
		tokens = append(tokens, m.buildExprTokens(e.Condition, src)...)
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenQuestion, Bytes: []byte(" ? ")})
		tokens = append(tokens, m.buildExprTokens(e.TrueResult, src)...)
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenColon, Bytes: []byte(" : ")})
		tokens = append(tokens, m.buildExprTokens(e.FalseResult, src)...)

	default:
		// Splats, template wraps and other nodes without a case: copy the
		// source. Only synthesized nodes have no source, and they're all
		// handled above, so the marker means a new synthesized type.
		if raw := sourceTokens(expr, src); raw != nil {
			return raw
		}
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenComment, Bytes: []byte(unknownExprMarker)})
		tokens = append(tokens, &hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte("null")})
	}

	return tokens
}

// sourceOrBuiltTokens copies expr as written in src, and prints it only when
// the migrator built it. The parts of a parsed for expression never need
// rewriting, and re-printing them can change what a rule matches.
func (m *V4ToV5Migrator) sourceOrBuiltTokens(expr hclsyntax.Expression, src []byte) hclwrite.Tokens {
	if tokens := sourceTokens(expr, src); tokens != nil {
		return tokens
	}
	return m.buildExprTokens(expr, src)
}

// sourceTokens returns the tokens for expr as written in src, or nil when expr
// has no source (it was built by the migrator, not parsed).
func sourceTokens(expr hclsyntax.Expression, src []byte) hclwrite.Tokens {
	r := expr.Range()
	if r.Empty() || r.End.Byte > len(src) {
		return nil
	}
	// The parentheses let expr span lines, as it can inside [for ...].
	f, diags := hclwrite.ParseConfig([]byte(fmt.Sprintf("x = (%s)", r.SliceBytes(src))), "", hcl.InitialPos)
	if diags.HasErrors() {
		return nil
	}
	tokens := f.Body().GetAttribute("x").Expr().BuildTokens(nil)
	tokens = tokens[1 : len(tokens)-1]
	if len(tokens) > 0 {
		tokens[0].SpacesBefore = 0
	}
	return tokens
}

// binaryOperators maps HCL binary operations back to their source syntax
var binaryOperators = map[*hclsyntax.Operation]string{
	hclsyntax.OpLogicalOr:          "||",
	hclsyntax.OpLogicalAnd:         "&&",
	hclsyntax.OpEqual:              "==",
	hclsyntax.OpNotEqual:           "!=",
	hclsyntax.OpGreaterThan:        ">",
	hclsyntax.OpGreaterThanOrEqual: ">=",
	hclsyntax.OpLessThan:           "<",
	hclsyntax.OpLessThanOrEqual:    "<=",
	hclsyntax.OpAdd:                "+",
	hclsyntax.OpSubtract:           "-",
	hclsyntax.OpMultiply:           "*",
	hclsyntax.OpDivide:             "/",
	hclsyntax.OpModulo:             "%",
}

// normalizeIP adds /32 suffix to single IP addresses without CIDR notation
// The Cloudflare API normalizes single IPs to /32 format
func normalizeIP(ip string) string {
	// Check if IP already has CIDR notation (contains '/')
	if !strings.Contains(ip, "/") {
		// Single IP address - add /32 suffix
		return ip + "/32"
	}
	return ip
}

// normalizeIPExpression normalizes IP address literals in HCL expressions
func (m *V4ToV5Migrator) normalizeIPExpression(expr hclsyntax.Expression) hclsyntax.Expression {
	// Check if it's a string literal
	if lit, ok := expr.(*hclsyntax.LiteralValueExpr); ok {
		if lit.Val.Type() == cty.String {
			ipStr := lit.Val.AsString()
			normalizedIP := normalizeIP(ipStr)
			if normalizedIP != ipStr {
				// Return new literal with normalized IP
				return &hclsyntax.LiteralValueExpr{
					Val:      cty.StringVal(normalizedIP),
					SrcRange: lit.SrcRange,
				}
			}
		}
	}
	// Return original expression if not a string literal or already normalized
	return expr
}

// normalizeIPsInSource normalizes IP addresses in HCL source code
// Finds IP addresses in quoted strings and adds /32 suffix if missing
func (m *V4ToV5Migrator) normalizeIPsInSource(src string) string {
	// Regex to match: "X.X.X.X" (IPv4 address in quotes)
	// We'll check in the replacement function if it already has CIDR
	ipPattern := regexp.MustCompile(`"(\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}(/\d+)?)"`)

	// Replace function that adds /32 to the IP if it doesn't have CIDR
	return tfhcl.ReplaceOutsideForFilters(src, func(part string) string {
		return ipPattern.ReplaceAllStringFunc(part, func(match string) string {
			// match is like "192.168.1.1" or "192.168.1.1/24"
			// Extract the IP with CIDR if present (remove quotes)
			ipWithCIDR := match[1 : len(match)-1]
			// Check if it already has CIDR notation
			if strings.Contains(ipWithCIDR, "/") {
				// Already has CIDR, return as-is
				return match
			}
			// Add /32 suffix
			return `"` + ipWithCIDR + `/32"`
		})
	})
}
