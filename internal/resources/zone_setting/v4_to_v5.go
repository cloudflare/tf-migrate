package zone_setting

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/cloudflare/tf-migrate/internal"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"
)

// V4ToV5Migrator handles the migration of cloudflare_zone_settings_override from v4 to v5
// This is a special case: one v4 resource splits into multiple v5 cloudflare_zone_setting resources
type V4ToV5Migrator struct{}

func NewV4ToV5Migrator() transform.ResourceTransformer {
	migrator := &V4ToV5Migrator{}
	// Register with OLD v4 name
	internal.RegisterMigrator("cloudflare_zone_settings_override", "v4", "v5", migrator)
	return migrator
}

func (m *V4ToV5Migrator) CanHandle(resourceType string) bool {
	return resourceType == "cloudflare_zone_settings_override"
}

func (m *V4ToV5Migrator) GetResourceType() string {
	// Return the NEW v5 resource type
	return "cloudflare_zone_setting"
}

// Preprocess handles any string-level transformations before HCL parsing
// For zone_settings_override, no preprocessing is needed
func (m *V4ToV5Migrator) Preprocess(content string) string {
	return content
}

// TransformPhaseOne implements the PhaseOneTransformer interface.
// It returns a removed {} block for the cloudflare_zone_settings_override resource.
// The caller (runPhaseOne) comments out the original resource block in the file
// and appends this removed {} block after it. Terraform only sees the removed {}
// block (the resource block is a comment), so no coexistence error occurs, and
// the v4 provider drops the state entry without destroying infrastructure.
func (m *V4ToV5Migrator) TransformPhaseOne(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	if len(block.Labels()) < 2 {
		return nil, fmt.Errorf("invalid resource block: expected 2 labels, got %d", len(block.Labels()))
	}
	baseName := block.Labels()[1]

	// The removed {} block address must be a bare resource address —
	// Terraform does not allow instance keys ([0], ["key"]) in removed blocks.
	// The removed block applies to all instances of the resource.
	removedAddr := "cloudflare_zone_settings_override." + baseName
	removedBlock := tfhcl.CreateRemovedBlock(removedAddr)
	return &transform.TransformResult{
		Blocks:         []*hclwrite.Block{removedBlock},
		RemoveOriginal: false, // originals stay untouched — removed {} go to a separate cleanup file
	}, nil
}

// TransformConfig performs the one-to-many transformation:
// One cloudflare_zone_settings_override → Multiple cloudflare_zone_setting resources
func (m *V4ToV5Migrator) TransformConfig(ctx *transform.Context, block *hclwrite.Block) (*transform.TransformResult, error) {
	var newBlocks []*hclwrite.Block

	// Extract the original resource name (e.g., "example" from cloudflare_zone_settings_override "example")
	if len(block.Labels()) < 2 {
		return nil, fmt.Errorf("invalid resource block: expected 2 labels, got %d", len(block.Labels()))
	}
	baseName := block.Labels()[1]

	// Get zone_id attribute - we'll reuse this for all new resources
	zoneIDAttr := block.Body().GetAttribute("zone_id")
	if zoneIDAttr == nil {
		return nil, fmt.Errorf("zone_id attribute not found in resource %s", baseName)
	}

	// Extract meta-arguments (count, for_each, lifecycle, depends_on, etc.)
	// These need to be copied to all generated resources
	metaArgs := m.extractMetaArguments(block)

	// Settings with no v5 equivalent, collected so they can be reported.
	var droppedSettings []string
	var generatedNames []string
	importCount := 0

	// State cleanup is handled automatically by the phased migration flow.
	// The stateAddr is still used for the MIGRATION NOTES comment below.
	stateAddr := "cloudflare_zone_settings_override." + baseName
	if metaArgs != nil && metaArgs.count != nil {
		stateAddr += "[0]"
	}
	_ = stateAddr // used in MIGRATION NOTES comment inside the removed block

	// Find the settings block
	var settingsBlock *hclwrite.Block
	for _, b := range block.Body().Blocks() {
		if b.Type() == "settings" {
			settingsBlock = b
			break
		}
	}

	if settingsBlock == nil {
		// No settings block — emit only the removed block to clean up state.
		removedBlock := tfhcl.CreateRemovedBlock("cloudflare_zone_settings_override." + baseName)
		return &transform.TransformResult{
			Blocks:         []*hclwrite.Block{removedBlock},
			RemoveOriginal: true,
		}, nil
	}

	// Process each attribute in the settings block in sorted order for deterministic output
	// Each attribute becomes a separate cloudflare_zone_setting resource
	attrs := settingsBlock.Body().Attributes()
	var attrNames []string
	for attrName := range attrs {
		attrNames = append(attrNames, attrName)
	}
	sort.Strings(attrNames)

	generatedSettings := map[string]bool{}
	for _, attrName := range attrNames {
		if !isDeprecatedSetting(attrName) {
			generatedSettings[attrName] = true
		}
	}
	for _, nestedBlock := range settingsBlock.Body().Blocks() {
		if !isDeprecatedSetting(nestedBlock.Type()) {
			generatedSettings[nestedBlock.Type()] = true
		}
	}
	m.resolveIgnoreChanges(ctx, baseName, metaArgs, generatedSettings)

	for _, attrName := range attrNames {
		attr := attrs[attrName]
		// Skip deprecated settings
		if isDeprecatedSetting(attrName) {
			droppedSettings = append(droppedSettings, attrName)
			continue
		}

		// Map the setting name (e.g., "zero_rtt" → "0rtt")
		settingID := mapSettingName(attrName)

		// Generate resource name: {original_name}_{setting_name}
		resourceName := baseName + "_" + attrName

		// Create new cloudflare_zone_setting resource
		newResource := m.createZoneSettingResource(resourceName, settingID, zoneIDAttr, attr)
		m.copyMetaArguments(newResource, metaArgs, attrName)
		newBlocks = append(newBlocks, newResource)

		// Generate import block: id = "${zone_id}/{setting_id}"
		// Import blocks are only valid in the root module, so the e2e runner
		// hoists them from module subdirectories to root main.tf automatically.
		generatedNames = append(generatedNames, resourceName)

		// Skip import blocks for count-based resources: count is not supported
		// on import blocks, and the resource may not exist when count = 0.
		// for_each is supported (Terraform 1.7+) and is copied to the import block.
		if metaArgs == nil || metaArgs.count == nil {
			importBlock := m.createImportBlock(resourceName, settingID, zoneIDAttr)
			importCount++
			m.copyIterationMetaArguments(importBlock, metaArgs)
			newBlocks = append(newBlocks, importBlock)
		}
	}

	// Process nested blocks (minify, mobile_redirect, security_header, nel, aegis)
	for _, nestedBlock := range settingsBlock.Body().Blocks() {
		settingID := nestedBlock.Type()
		resourceName := baseName + "_" + settingID

		// Skip deprecated settings
		if isDeprecatedSetting(settingID) {
			droppedSettings = append(droppedSettings, settingID)
			continue
		}

		var newResource *hclwrite.Block
		if settingID == "security_header" {
			newResource = m.transformSecurityHeaderBlock(resourceName, settingID, zoneIDAttr, nestedBlock)
		} else {
			newResource = m.transformNestedBlock(resourceName, settingID, zoneIDAttr, nestedBlock)
		}
		m.copyMetaArguments(newResource, metaArgs, settingID)
		newBlocks = append(newBlocks, newResource)

		if metaArgs == nil || metaArgs.count == nil {
			importBlock := m.createImportBlock(resourceName, settingID, zoneIDAttr)
			importCount++
			m.copyIterationMetaArguments(importBlock, metaArgs)
			newBlocks = append(newBlocks, importBlock)
		}
	}

	// Emit a `removed` block so Terraform drops the old cloudflare_zone_settings_override
	// state entry without attempting to destroy it (requires Terraform 1.7+).
	removedBlock := tfhcl.CreateRemovedBlock("cloudflare_zone_settings_override." + baseName)

	// Inject a note about import block hoisting for child module users.
	// State cleanup is handled automatically by the phased migration flow.
	notes := hclwrite.Tokens{
		{Type: hclsyntax.TokenComment, Bytes: []byte(
			"# NOTE: The import blocks above are only valid in the root Terraform module.\n" +
				"# If this file is a child module, move the import blocks to your root\n" +
				"# module and prefix 'to' with the module path:\n" +
				"#   to = module.mymod.cloudflare_zone_setting." + baseName + "_<setting>\n",
		)},
	}
	removedBlock.Body().AppendUnstructuredTokens(notes)
	newBlocks = append(newBlocks, removedBlock)

	if len(droppedSettings) > 0 {
		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary: fmt.Sprintf(
				"Setting(s) dropped from cloudflare_zone_settings_override.%s", baseName),
			Detail: fmt.Sprintf(
				"The following setting(s) have no equivalent in v5 and have been "+
					"dropped:\n\n  %s\n\n"+
					"They are no longer managed by Terraform. Their current state at the "+
					"API is left untouched; check it matches what you intend.",
				strings.Join(droppedSettings, "\n  ")),
		})
	}

	// Terraform import blocks do not support count, so the generated resources
	// cannot be imported automatically and would otherwise be created anew.
	if metaArgs != nil && metaArgs.count != nil && len(generatedNames) > 0 {
		var cmds []string
		for _, name := range generatedNames {
			cmds = append(cmds, fmt.Sprintf(
				"  terraform import 'cloudflare_zone_setting.%s[0]' <zone_id>/<setting_id>", name))
		}
		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary: fmt.Sprintf(
				"Action required: import blocks not generated for cloudflare_zone_settings_override.%s",
				baseName),
			Detail: fmt.Sprintf(
				"This resource uses count, and Terraform import blocks do not support "+
					"count, so no import blocks were generated for the %d resource(s) "+
					"derived from it.\n\n"+
					"These settings already exist at the API. Without an import, the next "+
					"apply will try to create them. Import them by hand first:\n\n%s\n\n"+
					"Adjust the index to match each instance when count is greater than 1.",
				len(generatedNames), strings.Join(cmds, "\n")),
		})
	}

	// Import blocks are only valid in the root module. If this file sits in a
	// child module, Terraform rejects them at plan time. The note injected into
	// the removed block above is easy to miss, so surface it as a warning too.
	if importCount > 0 && looksLikeChildModule(ctx.FilePath) {
		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			// With --recursive, tf-migrate moves the blocks into the module
			// call when it can, and drops this warning by Subject.Filename.
			Subject: &hcl.Range{Filename: ctx.FilePath},
			Summary: fmt.Sprintf(
				"Action required: move %d import block(s) for cloudflare_zone_settings_override.%s to the root module",
				importCount, baseName),
			Detail: fmt.Sprintf(
				"%s has no .terraform.lock.hcl or .terraform directory, so it looks like "+
					"a child module. Terraform only accepts import blocks in the root module "+
					"and rejects these at plan time.\n\n"+
					"Move the generated import blocks to the root module that calls this "+
					"module, and prefix 'to' with the module address:\n\n"+
					"  to = module.<name>.cloudflare_zone_setting.%s_<setting>\n\n"+
					"If the module is called with for_each, use module.<name>[each.key] and a "+
					"for_each import block (Terraform 1.7+).",
				filepath.Dir(ctx.FilePath), baseName),
		})
	}

	return &transform.TransformResult{
		Blocks:         newBlocks,
		RemoveOriginal: true,
	}, nil
}

// createZoneSettingResource creates a new cloudflare_zone_setting resource for a simple attribute
func (m *V4ToV5Migrator) createZoneSettingResource(resourceName, settingID string, zoneIDAttr, valueAttr *hclwrite.Attribute) *hclwrite.Block {
	block := hclwrite.NewBlock("resource", []string{"cloudflare_zone_setting", resourceName})
	body := block.Body()

	// Set zone_id with the expression from the original attribute
	if zoneIDAttr != nil {
		tokens := zoneIDAttr.Expr().BuildTokens(nil)
		body.SetAttributeRaw("zone_id", tokens)
	}

	// Set setting_id as a literal string
	body.SetAttributeValue("setting_id", cty.StringVal(settingID))

	// Set value with the expression from the original attribute
	if valueAttr != nil {
		tokens := valueAttr.Expr().BuildTokens(nil)
		body.SetAttributeRaw("value", tokens)
	}

	return block
}

// transformNestedBlock converts a nested block (like minify, nel) into a cloudflare_zone_setting resource
// The block's attributes become an object value
func (m *V4ToV5Migrator) transformNestedBlock(resourceName, settingID string, zoneIDAttr *hclwrite.Attribute, nestedBlock *hclwrite.Block) *hclwrite.Block {
	block := hclwrite.NewBlock("resource", []string{"cloudflare_zone_setting", resourceName})
	body := block.Body()

	// Set zone_id
	if zoneIDAttr != nil {
		tokens := zoneIDAttr.Expr().BuildTokens(nil)
		body.SetAttributeRaw("zone_id", tokens)
	}

	// Set setting_id
	body.SetAttributeValue("setting_id", cty.StringVal(settingID))

	// Build object tokens from the nested block's attributes
	objectTokens := m.buildObjectFromBlock(nestedBlock)
	body.SetAttributeRaw("value", objectTokens)

	return block
}

// transformSecurityHeaderBlock handles the special case of security_header
// which requires wrapping in strict_transport_security for the v5 API
func (m *V4ToV5Migrator) transformSecurityHeaderBlock(resourceName, settingID string, zoneIDAttr *hclwrite.Attribute, securityHeaderBlock *hclwrite.Block) *hclwrite.Block {
	block := hclwrite.NewBlock("resource", []string{"cloudflare_zone_setting", resourceName})
	body := block.Body()

	// Set zone_id
	if zoneIDAttr != nil {
		tokens := zoneIDAttr.Expr().BuildTokens(nil)
		body.SetAttributeRaw("zone_id", tokens)
	}

	// Set setting_id
	body.SetAttributeValue("setting_id", cty.StringVal(settingID))

	// Build inner object from the security_header block
	innerObjectTokens := m.buildObjectFromBlock(securityHeaderBlock)

	// Create wrapper object with strict_transport_security key
	wrapperTokens := []*hclwrite.Token{
		{Type: hclsyntax.TokenOBrace, Bytes: []byte("{")},
		{Type: hclsyntax.TokenNewline, Bytes: []byte("\n")},
		{Type: hclsyntax.TokenIdent, Bytes: []byte("    strict_transport_security")},
		{Type: hclsyntax.TokenEqual, Bytes: []byte(" = ")},
	}
	wrapperTokens = append(wrapperTokens, innerObjectTokens...)
	wrapperTokens = append(wrapperTokens,
		[]*hclwrite.Token{
			{Type: hclsyntax.TokenNewline, Bytes: []byte("\n")},
			{Type: hclsyntax.TokenCBrace, Bytes: []byte("  }")},
		}...)

	body.SetAttributeRaw("value", wrapperTokens)

	return block
}

// buildObjectFromBlock creates HCL object tokens from a block's attributes
// Sorts attributes alphabetically for consistent output
func (m *V4ToV5Migrator) buildObjectFromBlock(block *hclwrite.Block) hclwrite.Tokens {
	// Get all attributes from the block
	attrs := block.Body().Attributes()

	// Sort attribute names for deterministic output
	var names []string
	for name := range attrs {
		names = append(names, name)
	}
	sort.Strings(names)

	// Build a list of attribute tokens in sorted order
	var attrTokens []hclwrite.ObjectAttrTokens

	for _, name := range names {
		attr := attrs[name]
		// Create tokens for the attribute name
		nameTokens := hclwrite.TokensForIdentifier(name)

		// Get the value tokens from the attribute's expression
		valueTokens := attr.Expr().BuildTokens(nil)

		attrTokens = append(attrTokens, hclwrite.ObjectAttrTokens{
			Name:  nameTokens,
			Value: valueTokens,
		})
	}

	// Use the built-in TokensForObject function to create properly formatted object tokens
	return hclwrite.TokensForObject(attrTokens)
}

// createImportBlock generates an import block for a cloudflare_zone_setting resource
// Import ID format: ${zone_id}/{setting_id}
func (m *V4ToV5Migrator) createImportBlock(resourceName, settingID string, zoneIDAttr *hclwrite.Attribute) *hclwrite.Block {
	block := hclwrite.NewBlock("import", nil)
	body := block.Body()

	// Build the "to" value: cloudflare_zone_setting.resource_name
	toTokens := buildResourceReference("cloudflare_zone_setting", resourceName)
	body.SetAttributeRaw("to", toTokens)

	// Build the "id" value: "${zone_id}/{setting_id}"
	if zoneIDAttr != nil {
		zoneIDTokens := zoneIDAttr.Expr().BuildTokens(nil)
		idTokens := buildTemplateStringTokens(zoneIDTokens, "/"+settingID)
		body.SetAttributeRaw("id", idTokens)
	}

	return block
}

// GetResourceRename returns the v4 and v5 resource type names for zone_setting.
// This resource is renamed from cloudflare_zone_settings_override to cloudflare_zone_setting.
func (m *V4ToV5Migrator) GetResourceRename() ([]string, string) {
	return []string{"cloudflare_zone_settings_override"}, "cloudflare_zone_setting"
}

// isDeprecatedSetting checks if a setting should be skipped during migration
func isDeprecatedSetting(settingName string) bool {
	deprecatedSettings := map[string]bool{
		"universal_ssl": true, // No longer exists in zone settings API
	}
	return deprecatedSettings[settingName]
}

// mapSettingName translates v4 setting names to v5 setting IDs
// This handles cases where the v4 provider used different names than the API
func mapSettingName(v4Name string) string {
	settingNameMap := map[string]string{
		"zero_rtt": "0rtt", // v4 used "zero_rtt" but API expects "0rtt"
	}

	if v5Name, exists := settingNameMap[v4Name]; exists {
		return v5Name
	}
	return v4Name
}

// buildResourceReference creates tokens for a resource reference
// e.g., cloudflare_zone_setting.resource_name
func buildResourceReference(resourceType, resourceName string) hclwrite.Tokens {
	return hclwrite.Tokens{
		{Type: hclsyntax.TokenIdent, Bytes: []byte(resourceType)},
		{Type: hclsyntax.TokenDot, Bytes: []byte(".")},
		{Type: hclsyntax.TokenIdent, Bytes: []byte(resourceName)},
	}
}

// buildTemplateStringTokens creates tokens for a template string
// e.g., "${zone_id}/setting_id" for variables or "literal/setting_id" for literals
func buildTemplateStringTokens(zoneIDTokens hclwrite.Tokens, suffix string) hclwrite.Tokens {
	// Check if zone_id is a literal string (OQuote, QuotedLit, CQuote pattern)
	if len(zoneIDTokens) == 3 &&
		zoneIDTokens[0].Type == hclsyntax.TokenOQuote &&
		zoneIDTokens[1].Type == hclsyntax.TokenQuotedLit &&
		zoneIDTokens[2].Type == hclsyntax.TokenCQuote {
		// It's a literal string, so concatenate directly without template interpolation
		literalValue := string(zoneIDTokens[1].Bytes)
		return hclwrite.Tokens{
			{Type: hclsyntax.TokenOQuote, Bytes: []byte(`"`)},
			{Type: hclsyntax.TokenQuotedLit, Bytes: []byte(literalValue + suffix)},
			{Type: hclsyntax.TokenCQuote, Bytes: []byte(`"`)},
		}
	}

	// It's a variable or expression, use template interpolation
	tokens := hclwrite.Tokens{
		{Type: hclsyntax.TokenOQuote, Bytes: []byte(`"`)},
		{Type: hclsyntax.TokenTemplateInterp, Bytes: []byte("${")},
	}

	// Append the zone_id tokens (variable reference or complex expression)
	tokens = append(tokens, zoneIDTokens...)

	tokens = append(tokens,
		&hclwrite.Token{Type: hclsyntax.TokenTemplateSeqEnd, Bytes: []byte("}")},
		&hclwrite.Token{Type: hclsyntax.TokenQuotedLit, Bytes: []byte(suffix)},
		&hclwrite.Token{Type: hclsyntax.TokenCQuote, Bytes: []byte(`"`)},
	)

	return tokens
}

// metaArguments holds meta-arguments extracted from a resource block
type metaArguments struct {
	count     *hclwrite.Attribute
	forEach   *hclwrite.Attribute
	lifecycle *hclwrite.Block
	dependsOn *hclwrite.Attribute
	provider  *hclwrite.Attribute
	timeouts  *hclwrite.Block

	ignoreChanges ignoreChangesPlan
}

// ignoreChangesPlan is the v4 lifecycle.ignore_changes list translated to the
// generated per-setting resources, where the only ignorable field is value.
type ignoreChangesPlan struct {
	all         bool            // ignore_changes = all
	allSettings bool            // ignore_changes = [settings] or [settings[0]]
	settings    map[string]bool // v4 setting names whose value is ignored
}

// resolveIgnoreChanges maps the v4 ignore_changes entries onto the generated
// resources and reports, as warnings, entries that had to be widened to
// [value] or could not be mapped at all.
func (m *V4ToV5Migrator) resolveIgnoreChanges(ctx *transform.Context, baseName string, meta *metaArguments, generated map[string]bool) {
	if meta == nil || meta.lifecycle == nil {
		return
	}
	attr := meta.lifecycle.Body().GetAttribute("ignore_changes")
	if attr == nil {
		return
	}
	meta.ignoreChanges.settings = map[string]bool{}

	src := strings.TrimSpace(string(attr.Expr().BuildTokens(nil).Bytes()))
	resourceAddr := "cloudflare_zone_settings_override." + baseName
	var widened, unmapped []string

	expr, diags := hclsyntax.ParseExpression([]byte(src), "ignore_changes", hcl.InitialPos)
	if diags.HasErrors() {
		unmapped = append(unmapped, src)
	} else if trav, d := hcl.AbsTraversalForExpr(expr); !d.HasErrors() && len(trav) == 1 && trav.RootName() == "all" {
		meta.ignoreChanges.all = true
	} else if tuple, ok := expr.(*hclsyntax.TupleConsExpr); ok {
		for _, item := range tuple.Exprs {
			entry := strings.TrimSpace(string(src[item.Range().Start.Byte:item.Range().End.Byte]))
			setting, deep, ok := settingFromIgnorePath(item)
			switch {
			case !ok:
				unmapped = append(unmapped, entry)
			case setting == "":
				meta.ignoreChanges.allSettings = true
			case !generated[setting]:
				unmapped = append(unmapped, entry)
			default:
				meta.ignoreChanges.settings[setting] = true
				if deep {
					widened = append(widened, fmt.Sprintf("%s -> cloudflare_zone_setting.%s_%s: [value]", entry, baseName, setting))
				}
			}
		}
	} else {
		unmapped = append(unmapped, src)
	}

	if len(widened) > 0 {
		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary:  fmt.Sprintf("ignore_changes widened to [value] for %s", resourceAddr),
			Detail: fmt.Sprintf(
				"In v5 each setting is a separate cloudflare_zone_setting resource whose "+
					"whole configuration is a single value attribute, so nested ignore_changes "+
					"paths were widened to ignore the entire value:\n\n  %s\n\n"+
					"Changes to the other fields of these settings are now ignored as well.",
				strings.Join(widened, "\n  ")),
		})
	}
	if len(unmapped) > 0 {
		ctx.Diagnostics = append(ctx.Diagnostics, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary:  fmt.Sprintf("ignore_changes entries not migrated for %s", resourceAddr),
			Detail: fmt.Sprintf(
				"The following ignore_changes entries do not correspond to any generated "+
					"cloudflare_zone_setting resource and were dropped:\n\n  %s\n\n"+
					"If you still need them, add a lifecycle { ignore_changes = [...] } block "+
					"by hand to the relevant cloudflare_zone_setting.%s_<setting> resources.",
				strings.Join(unmapped, "\n  "), baseName),
		})
	}
}

// settingFromIgnorePath extracts the v4 setting name from an ignore_changes
// entry such as settings[0].polish, settings.0.polish or a deeper path like
// settings[0].security_header[0].max_age (deep = true). An empty setting with
// ok = true means the entry covers the whole settings block.
func settingFromIgnorePath(expr hclsyntax.Expression) (setting string, deep bool, ok bool) {
	var trav hcl.Traversal
	if tmpl, isTmpl := expr.(*hclsyntax.TemplateExpr); isTmpl && tmpl.IsStringLiteral() {
		// Legacy quoted form: ignore_changes = ["settings.0.polish"]
		v, _ := tmpl.Value(nil)
		t, d := hclsyntax.ParseTraversalAbs([]byte(v.AsString()), "", hcl.InitialPos)
		if d.HasErrors() {
			return "", false, false
		}
		trav = t
	} else {
		t, d := hcl.AbsTraversalForExpr(expr)
		if d.HasErrors() {
			return "", false, false
		}
		trav = t
	}

	if trav.RootName() != "settings" {
		return "", false, false
	}
	rest := trav[1:]
	if len(rest) > 0 {
		if _, isIndex := rest[0].(hcl.TraverseIndex); isIndex {
			rest = rest[1:]
		}
	}
	if len(rest) == 0 {
		return "", false, true
	}
	name, isAttr := rest[0].(hcl.TraverseAttr)
	if !isAttr {
		return "", false, false
	}
	return name.Name, len(rest) > 1, true
}

// extractMetaArguments extracts meta-arguments from the original resource block
func (m *V4ToV5Migrator) extractMetaArguments(block *hclwrite.Block) *metaArguments {
	body := block.Body()
	meta := &metaArguments{}

	// Extract count and for_each
	if attr := body.GetAttribute("count"); attr != nil {
		meta.count = attr
	}
	if attr := body.GetAttribute("for_each"); attr != nil {
		meta.forEach = attr
	}
	if attr := body.GetAttribute("depends_on"); attr != nil {
		meta.dependsOn = attr
	}
	if attr := body.GetAttribute("provider"); attr != nil {
		meta.provider = attr
	}

	// Extract lifecycle and timeouts blocks
	for _, b := range body.Blocks() {
		switch b.Type() {
		case "lifecycle":
			meta.lifecycle = b
		case "timeouts":
			meta.timeouts = b
		}
	}

	return meta
}

// copyMetaArguments copies meta-arguments to a new resource block
// For zone_setting, we need special handling of lifecycle blocks because
// ignore_changes paths need to be transformed from v4 to v5 structure
func (m *V4ToV5Migrator) copyMetaArguments(newBlock *hclwrite.Block, meta *metaArguments, v4SettingName string) {
	if meta == nil {
		return
	}

	body := newBlock.Body()

	// Copy count
	if meta.count != nil {
		tokens := meta.count.Expr().BuildTokens(nil)
		body.SetAttributeRaw("count", tokens)
	}

	// Copy for_each
	if meta.forEach != nil {
		tokens := meta.forEach.Expr().BuildTokens(nil)
		body.SetAttributeRaw("for_each", tokens)
	}

	// Copy depends_on
	if meta.dependsOn != nil {
		tokens := meta.dependsOn.Expr().BuildTokens(nil)
		body.SetAttributeRaw("depends_on", tokens)
	}

	// Copy provider
	if meta.provider != nil {
		tokens := meta.provider.Expr().BuildTokens(nil)
		body.SetAttributeRaw("provider", tokens)
	}

	// Copy the lifecycle block. The v4 ignore_changes list is not copied
	// verbatim: its settings[0].xxx paths do not exist in v5, so it is
	// replaced by the per-setting mapping computed in resolveIgnoreChanges.
	if meta.lifecycle != nil {
		var names []string
		for name := range meta.lifecycle.Body().Attributes() {
			if name != "ignore_changes" {
				names = append(names, name)
			}
		}
		var ignoreTokens hclwrite.Tokens
		switch {
		case meta.ignoreChanges.all:
			ignoreTokens = hclwrite.TokensForIdentifier("all")
		case meta.ignoreChanges.allSettings || meta.ignoreChanges.settings[v4SettingName]:
			ignoreTokens = hclwrite.TokensForTuple([]hclwrite.Tokens{hclwrite.TokensForIdentifier("value")})
		}
		if ignoreTokens != nil {
			names = append(names, "ignore_changes")
		}
		// Sorted so the generated output is deterministic.
		sort.Strings(names)

		if len(names) > 0 {
			lifecycleBlock := body.AppendNewBlock("lifecycle", nil)
			for _, name := range names {
				if name == "ignore_changes" {
					lifecycleBlock.Body().SetAttributeRaw(name, ignoreTokens)
					continue
				}
				attr := meta.lifecycle.Body().GetAttribute(name)
				lifecycleBlock.Body().SetAttributeRaw(name, attr.Expr().BuildTokens(nil))
			}
		}
	}

	// Copy timeouts block
	if meta.timeouts != nil {
		timeoutsBlock := body.AppendNewBlock("timeouts", nil)
		m.copyBlockContents(meta.timeouts.Body(), timeoutsBlock.Body())
	}
}

// copyIterationMetaArguments copies count/for_each to import blocks
func (m *V4ToV5Migrator) copyIterationMetaArguments(importBlock *hclwrite.Block, meta *metaArguments) {
	if meta == nil {
		return
	}

	body := importBlock.Body()

	// Copy count
	if meta.count != nil {
		tokens := meta.count.Expr().BuildTokens(nil)
		body.SetAttributeRaw("count", tokens)
	}

	// Copy for_each
	if meta.forEach != nil {
		tokens := meta.forEach.Expr().BuildTokens(nil)
		body.SetAttributeRaw("for_each", tokens)
		// A for_each import must address one instance of the for_each resource.
		to := body.GetAttribute("to").Expr().BuildTokens(nil)
		body.SetAttributeRaw("to", append(to,
			&hclwrite.Token{Type: hclsyntax.TokenOBrack, Bytes: []byte("[")},
			&hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte("each")},
			&hclwrite.Token{Type: hclsyntax.TokenDot, Bytes: []byte(".")},
			&hclwrite.Token{Type: hclsyntax.TokenIdent, Bytes: []byte("key")},
			&hclwrite.Token{Type: hclsyntax.TokenCBrack, Bytes: []byte("]")},
		))
	}
}

// copyBlockContents copies all attributes and nested blocks from source to destination
func (m *V4ToV5Migrator) copyBlockContents(src, dst *hclwrite.Body) {
	// Copy attributes
	for name, attr := range src.Attributes() {
		tokens := attr.Expr().BuildTokens(nil)
		dst.SetAttributeRaw(name, tokens)
	}

	// Copy nested blocks
	for _, block := range src.Blocks() {
		newBlock := dst.AppendNewBlock(block.Type(), block.Labels())
		m.copyBlockContents(block.Body(), newBlock.Body())
	}
}

// looksLikeChildModule reports whether the directory holding path appears to be
// a child module rather than a root module. Root modules have been initialised,
// so they have a .terraform.lock.hcl or a .terraform directory; child modules
// have neither. An uninitialised root also matches, which is why callers word
// the result as a likelihood. An empty path (unit tests) is never a child.
func looksLikeChildModule(path string) bool {
	if path == "" {
		return false
	}
	dir := filepath.Dir(path)
	for _, marker := range []string{".terraform.lock.hcl", ".terraform"} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return false
		}
	}
	return true
}
