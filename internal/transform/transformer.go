package transform

import (
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"
)

// DiagInfo is an informational diagnostic severity level.
// The hcl package only defines DiagError and DiagWarning; DiagInvalid (0) is
// the zero value and serves as our "info" tier. Diagnostics at this level are
// suppressed by default and only shown with --verbose.
const DiagInfo = hcl.DiagnosticSeverity(0) // same as hcl.DiagInvalid

// Context carries data through the transformation pipeline
type Context struct {
	Content       []byte
	Filename      string // Base filename (e.g., "main.tf")
	FilePath      string // Full path to the file (e.g., "/path/to/main.tf")
	CFGFile       *hclwrite.File
	CFGFiles      map[string]*hclwrite.File
	Diagnostics   hcl.Diagnostics
	Metadata      map[string]interface{}
	Resources     []string
	SourceVersion string // Source provider version (e.g., "v4")
	TargetVersion string // Target provider version (e.g., "v5")
}

// TransformResult represents the result of a resource transformation
type TransformResult struct {
	Blocks         []*hclwrite.Block
	RemoveOriginal bool
}

// ResourceTransformer defines the interface for resource-specific transformations
// Each resource implements the ResourceTransformer interface which defines how that resource
// handles the migration between major versions
type ResourceTransformer interface {
	CanHandle(resourceType string) bool
	// TransformConfig handles transformations:
	// - In-place: return {Blocks: [modifiedBlock], RemoveOriginal: false}
	// - Split: return {Blocks: newBlocks, RemoveOriginal: true}
	// - Remove: return {Blocks: nil, RemoveOriginal: true}
	TransformConfig(ctx *Context, block *hclwrite.Block) (*TransformResult, error)
	GetResourceType() string
	// Preprocess for string-level transformations before parsing
	Preprocess(content string) string
}

// PhaseOneTransformer is an optional interface for migrators whose v4 resource
// type has no schema in the v5 provider. These resources require a two-phase
// migration in Atlantis-managed workspaces where `terraform state rm` is disabled:
//
//   - Phase 1: append a `removed {}` block to the file while leaving the rest of
//     the config as v4. Committing and applying this lets Terraform drop the old
//     state entry via its own lifecycle, without any manual state surgery.
//   - Phase 2: run the full migration once the state is clean (the normal
//     `tf-migrate migrate` path).
//
// TransformPhaseOne receives the original v4 block and returns a TransformResult
// whose Blocks contains only the `removed {}` block (RemoveOriginal: false so the
// original resource block is left untouched).
type PhaseOneTransformer interface {
	TransformPhaseOne(ctx *Context, block *hclwrite.Block) (*TransformResult, error)
}

// PhaseOneFilter is optional for a PhaseOneTransformer whose resources only
// sometimes need phase 1. Without it, every resource of the type does.
type PhaseOneFilter interface {
	NeedsPhaseOne(filePath string, block *hclwrite.Block) bool
}

// NeedsPhaseOne reports whether block, declared in filePath, goes through
// phase 1 with migrator.
func NeedsPhaseOne(migrator ResourceTransformer, filePath string, block *hclwrite.Block) (PhaseOneTransformer, bool) {
	p1, ok := migrator.(PhaseOneTransformer)
	if !ok {
		return nil, false
	}
	if f, ok := migrator.(PhaseOneFilter); ok && !f.NeedsPhaseOne(filePath, block) {
		return nil, false
	}
	return p1, true
}

// ResourceRenamer is an optional interface that migrators can implement
// to expose resource type renames. This enables global cross-file reference updates.
//
// For resources with multiple v4 names (e.g., both "cloudflare_tunnel_route" and
// "cloudflare_zero_trust_tunnel_route" mapping to the same v5 name), return all old names
// in the oldTypes slice. This ensures cross-file references using any v4 name are updated.
type ResourceRenamer interface {
	// GetResourceRename returns the old resource type names and the new type name.
	// For resources with multiple v4 names, return all of them in oldTypes.
	// For resources with no rename, return the same name in both oldTypes and newType.
	GetResourceRename() (oldTypes []string, newType string)
}

// AttributeRename represents an attribute name change for a specific resource/datasource type
type AttributeRename struct {
	ResourceType string // The resource/datasource type (e.g., "cloudflare_zones", "data.cloudflare_zones")
	OldAttribute string // The old attribute name (e.g., "zones")
	NewAttribute string // The new attribute name (e.g., "result")

	// DropIndex marks a v4 block that v5 turned into a single nested
	// attribute: references also lose the [0] (or .0) index after the
	// attribute name, so saas_app[0].auth_type becomes saas_app.auth_type.
	// OldAttribute and NewAttribute may be the same.
	DropIndex bool

	// Suffix marks a v4 attribute whose value was NewAttribute followed by a
	// fixed string, so x.old becomes "${x.new}<Suffix>". A splat yields a list,
	// which this can't express, so it is left alone.
	Suffix string
}

// AttributeRenamer is an optional interface that migrators can implement
// to expose attribute renames. This enables global cross-file attribute reference updates.
type AttributeRenamer interface {
	// GetAttributeRenames returns a list of attribute renames for this migrator
	// Each rename specifies the resource type and the old/new attribute names
	GetAttributeRenames() []AttributeRename
}

// ComputedAttributeMapping represents a computed attribute reference that changes
// when a resource type is renamed. This handles cross-file references where both
// the resource type AND the computed attribute name change.
//
// Example: cloudflare_tunnel.example.secret → cloudflare_zero_trust_tunnel_cloudflared.example.tunnel_secret
type ComputedAttributeMapping struct {
	OldResourceType string // The old resource type name (e.g., "cloudflare_tunnel")
	OldAttribute    string // The old computed attribute name (e.g., "secret")
	NewResourceType string // The new resource type name (e.g., "cloudflare_zero_trust_tunnel_cloudflared")
	NewAttribute    string // The new computed attribute name (e.g., "name")
}

// ComputedAttributeMapper is an optional interface that migrators can implement
// to expose computed attribute mappings that change when resource types are renamed.
// This enables global cross-file reference updates for computed attributes.
type ComputedAttributeMapper interface {
	// GetComputedAttributeMappings returns a list of computed attribute mappings
	// Each mapping specifies how computed attribute references should be rewritten
	// when the resource type is renamed
	GetComputedAttributeMappings() []ComputedAttributeMapping
}

// InstanceRename is a resource rename that applies to one resource address,
// not to every resource of a type. It is needed when a single v4 type splits
// into several v5 types depending on each resource's own configuration, for
// example cloudflare_authenticated_origin_pulls_certificate with
// type = "per-hostname" becoming
// cloudflare_authenticated_origin_pulls_hostname_certificate.
type InstanceRename struct {
	OldType string // v4 resource type (e.g. "cloudflare_authenticated_origin_pulls_certificate")
	NewType string // v5 resource type (e.g. "cloudflare_authenticated_origin_pulls_hostname_certificate")
	Name    string // resource name label, shared by both addresses
	// Dir is the directory of the file that declares the resource. A resource
	// can only be referenced directly from its own module, so references are
	// rewritten only in files in this directory. Empty means every file.
	Dir string
	// File is the path of the file that declares the resource, as passed in
	// transform.Context.FilePath. When that file is also reached through
	// symlinks in other directories, each of those directories is a module
	// that declares the resource too, and references there are rewritten as
	// well. Optional.
	File string
}

// InstanceRenamer is an optional interface that migrators can implement to
// expose per-resource renames. Like ResourceRenamer, it is read during global
// postprocessing, after every file has been transformed, so references are
// updated regardless of which file declares the resource.
type InstanceRenamer interface {
	GetInstanceRenames() []InstanceRename
}

// InvalidAttributeReference describes a reference to a removed or changed
// attribute on the v5 resource type. When detected in
// cross-file references during postprocessing, tf-migrate emits a DiagWarning
// with the Suggestion text so the user knows how to fix it manually.
type InvalidAttributeReference struct {
	// ResourceType is the v5 resource type to scan for (e.g. "cloudflare_zero_trust_tunnel_cloudflared").
	ResourceType string
	// Attribute is the invalid attribute name (e.g. "tunnel_token").
	Attribute string
	// Suggestion is the human-readable guidance shown in the warning.
	Suggestion string
	// ReviewOnly reports a changed attribute shape that may require a rewrite,
	// even though the attribute name itself is still valid.
	ReviewOnly bool
}

// AttributeDataSource describes a v4 attribute that v5 moved to a data source.
// References to a named instance are rewritten to the data source, which is
// added next to the resource. Other references fall through to the
// InvalidAttributeReference for the same attribute, so declare one too.
type AttributeDataSource struct {
	ResourceType string // v5 resource type
	Attribute    string // attribute to replace, e.g. "tunnel_token"

	DataSource          string // e.g. "cloudflare_zero_trust_tunnel_cloudflared_token"
	DataSourceAttribute string // attribute that holds the value, e.g. "token"

	// Arguments are the data source's arguments, in order, each with the
	// attribute of the resource that supplies its value. The last one
	// identifies the resource.
	Arguments [][2]string

	// Note tells the user what the data source needs, such as a permission.
	Note string
}

// AttributeDataSourceMapper is an optional interface that migrators can
// implement to replace references to an attribute with a data source.
type AttributeDataSourceMapper interface {
	GetAttributeDataSources() []AttributeDataSource
}

// InvalidAttributeReferenceDetector is an optional interface that migrators can
// implement to declare attributes that are invalid in the v5 schema but may
// appear in cross-file references. The postprocessor scans all output files for
// matching references and emits a DiagWarning for each one found.
type InvalidAttributeReferenceDetector interface {
	GetInvalidAttributeReferences() []InvalidAttributeReference
}

// MigrationProvider specifies the interface for a migrator provider
// This is used to provide a way to get migrators for a given resource type
// a migrator defines the strategy which a resource uses to migrate the resource
// from a source version to target version
type MigrationProvider interface {
	GetMigrator(resourceType string, sourceVersion string, targetVersion string) ResourceTransformer
	GetAllMigrators(sourceVersion string, targetVersion string, resources ...string) []ResourceTransformer
}

type DefaultMigratorProvider struct {
	getFunc    func(string, string, string) ResourceTransformer
	getAllFunc func(string, string, ...string) []ResourceTransformer
}

func NewMigrationProvider(
	getFunc func(string, string, string) ResourceTransformer,
	getAllFunc func(string, string, ...string) []ResourceTransformer,
) MigrationProvider {
	return &DefaultMigratorProvider{
		getFunc:    getFunc,
		getAllFunc: getAllFunc,
	}
}

func (p *DefaultMigratorProvider) GetMigrator(resourceType string, sourceVersion string, targetVersion string) ResourceTransformer {
	if p.getFunc != nil {
		return p.getFunc(resourceType, sourceVersion, targetVersion)
	}
	return nil
}

func (p *DefaultMigratorProvider) GetAllMigrators(sourceVersion string, targetVersion string, resources ...string) []ResourceTransformer {
	if p.getAllFunc != nil {
		return p.getAllFunc(sourceVersion, targetVersion, resources...)
	}
	return []ResourceTransformer{}
}
