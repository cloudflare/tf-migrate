package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/cloudflare/tf-migrate/internal/transform"
)

// removedReplacementHint says what replaces a removed resource. It is shared
// by every reference in a warning, so it can't name a single resource.
const removedReplacementHint = "the resources that replace it, if any:\n" +
	"cloudflare_zone_settings_override.<name> becomes one cloudflare_zone_setting.<name>_<setting_id> per setting"

// phaseOneTypeCheck reports whether a v4 resource type's migrator implements
// PhaseOneTransformer, so its blocks may be commented out in phase 1 and
// replaced or dropped in the full migration.
type phaseOneTypeCheck func(resourceType string) bool

func phaseOneTypes(cfg config) phaseOneTypeCheck {
	providers := getProviders(cfg.resourcesToMigrate...)
	seen := map[string]bool{}
	return func(resourceType string) bool {
		if ok, cached := seen[resourceType]; cached {
			return ok
		}
		migrator := providers.GetMigrator(resourceType, cfg.sourceVersion, cfg.targetVersion)
		_, ok := migrator.(transform.PhaseOneTransformer)
		seen[resourceType] = migrator != nil && ok
		return seen[resourceType]
	}
}

// scanRemovedResourceReferences returns a warning for each reference, in
// files, to a resource of a phase-1 type that is not declared in the
// referring file's directory. Terraform only resolves a resource reference
// inside its own module, so the directory is the whole scope: once phase 1
// comments the resource out, or the full migration replaces it, every such
// reference fails with "Reference to undeclared resource".
//
// removed and moved blocks are skipped: tf-migrate writes removed blocks for
// these resources itself. A directory with a file that fails to parse is
// skipped, since a declaration in that file can't be ruled out.
func scanRemovedResourceReferences(log hclog.Logger, files []string, isPhaseOne phaseOneTypeCheck, phase1 bool) hcl.Diagnostics {
	byDir := map[string][]string{}
	for _, f := range files {
		byDir[filepath.Dir(f)] = append(byDir[filepath.Dir(f)], f)
	}
	dirs := make([]string, 0, len(byDir))
	for d := range byDir {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)

	type ref struct {
		addr string
		rng  hcl.Range
		file string
	}

	var diags hcl.Diagnostics
	for _, dir := range dirs {
		declared := map[string]bool{}
		var refs []ref
		parsed := true
		for _, file := range byDir[dir] {
			content, err := os.ReadFile(file)
			if err != nil {
				log.Warn("Failed to read file for removed-resource reference scan", "file", file, "error", err)
				parsed = false
				break
			}
			body, ok := parseSyntaxBody(log, content, file)
			if !ok {
				parsed = false
				break
			}
			for _, b := range body.Blocks {
				if b.Type == "resource" && len(b.Labels) == 2 {
					declared[b.Labels[0]+"."+b.Labels[1]] = true
				}
			}
			walkReferences(body, func(t hcl.Traversal) {
				if len(t) < 2 || !isPhaseOne(t.RootName()) {
					return
				}
				attr, ok := t[1].(hcl.TraverseAttr)
				if !ok {
					return
				}
				refs = append(refs, ref{addr: t.RootName() + "." + attr.Name, rng: t.SourceRange(), file: file})
			})
		}
		if !parsed {
			continue
		}
		for _, r := range refs {
			if declared[r.addr] {
				continue
			}
			rng := r.rng
			rng.Filename = filepath.Base(r.file)
			diags = append(diags, removedReferenceDiagnostic(r.addr, rng, r.file, phase1))
		}
	}
	return diags
}

// removedReferenceDiagnostic builds the warning for one reference. The first
// line of Detail names the reference, so printDiagnostics lists one line per
// reference under a shared summary and prints the instructions once.
func removedReferenceDiagnostic(addr string, rng hcl.Range, file string, phase1 bool) *hcl.Diagnostic {
	replacement := removedReplacementHint
	where := fmt.Sprintf("%s  (%s:%d)", addr, file, rng.Start.Line)
	var summary, detail string
	if phase1 {
		summary = "Action required: remove references to resources phase 1 comments out"
		detail = where + "\n\n" +
			"Phase 1 comments these resources out, so each reference makes the v4 plan fail with\n" +
			"\"Reference to undeclared resource\". Remove or comment out each one before you apply.\n" +
			"After phase 2, point it at " + replacement + "."
	} else {
		summary = "Action required: update references to resources the migration removed"
		detail = where + "\n\n" +
			"These resources don't exist after migration, so each reference makes the plan fail with\n" +
			"\"Reference to undeclared resource\". Point it at " + replacement + ".\n" +
			"An expression over the whole resource, such as length() or .id, has no single replacement."
	}
	return &hcl.Diagnostic{
		Severity: hcl.DiagWarning,
		Summary:  summary,
		Detail:   detail,
		Subject:  &rng,
	}
}

// walkReferences calls fn for each variable traversal in body's attributes,
// at any depth, except inside removed and moved blocks.
func walkReferences(body *hclsyntax.Body, fn func(hcl.Traversal)) {
	for _, attr := range body.Attributes {
		for _, t := range hclsyntax.Variables(attr.Expr) {
			fn(t)
		}
	}
	for _, b := range body.Blocks {
		if b.Type == "removed" || b.Type == "moved" {
			continue
		}
		walkReferences(b.Body, fn)
	}
}
