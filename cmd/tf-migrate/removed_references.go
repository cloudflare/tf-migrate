package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/cloudflare/tf-migrate/internal/accesspolicyphase"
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
// files and aliases are as returned by findTerraformFilesWithAliases: a file
// symlinked into other directories is in each of them, so its declarations
// count there too, and a reference in it is reported only when no directory
// it is in declares the resource.
//
// removed and moved blocks are skipped: tf-migrate writes removed blocks for
// these resources itself. In phase 1, so is the Access policy record file,
// which tf-migrate rewrites in the same run. A full migration scans it: once
// frozen it has no policy references, but run with --skip-phase-check after
// step 1 it still refers to the policies now replaced by removed blocks. A
// reference in a directory with a file
// that fails to parse is skipped, since a declaration in that file can't be
// ruled out.
func scanRemovedResourceReferences(log hclog.Logger, files []string, aliases map[string][]string, isPhaseOne phaseOneTypeCheck, phase1 bool) hcl.Diagnostics {
	type ref struct {
		addr string
		rng  hcl.Range
		file string
	}

	declared := map[string]map[string]bool{} // dir -> resource address
	unparsed := map[string]bool{}            // dirs with a file that didn't parse
	fileDirs := map[string][]string{}        // file -> every directory it is in
	var refs []ref

	sorted := append([]string(nil), files...)
	sort.Strings(sorted)
	for _, file := range sorted {
		if phase1 && filepath.Base(file) == accesspolicyphase.RecordFile {
			continue
		}
		dirs := []string{filepath.Dir(file)}
		for _, alias := range aliases[file] {
			dirs = append(dirs, filepath.Dir(alias))
		}
		fileDirs[file] = dirs

		content, err := os.ReadFile(file)
		var body *hclsyntax.Body
		ok := err == nil
		if err != nil {
			log.Warn("Failed to read file for removed-resource reference scan", "file", file, "error", err)
		} else {
			body, ok = parseSyntaxBody(log, content, file)
		}
		if !ok {
			for _, d := range dirs {
				unparsed[d] = true
			}
			continue
		}

		for _, b := range body.Blocks {
			if b.Type != "resource" || len(b.Labels) != 2 {
				continue
			}
			for _, d := range dirs {
				if declared[d] == nil {
					declared[d] = map[string]bool{}
				}
				declared[d][b.Labels[0]+"."+b.Labels[1]] = true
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

	var diags hcl.Diagnostics
refs:
	for _, r := range refs {
		for _, d := range fileDirs[r.file] {
			if unparsed[d] || declared[d][r.addr] {
				continue refs
			}
		}
		rng := r.rng
		rng.Filename = filepath.Base(r.file)
		diags = append(diags, removedReferenceDiagnostic(r.addr, rng, r.file, phase1))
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
