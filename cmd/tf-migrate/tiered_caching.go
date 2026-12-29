package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal/configfiles"
	"github.com/cloudflare/tf-migrate/internal/handlers"
	"github.com/cloudflare/tf-migrate/internal/resources/argo"
	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

const argoTieredCachingType = "cloudflare_argo_tiered_caching"

// tieredCachingFile is a migrated file this step may edit.
type tieredCachingFile struct {
	*migratedFile
	// blank is the file's blank-line layout before any block is removed, so
	// only the blank lines left by removed blocks are collapsed afterwards.
	blank handlers.BlankLineLimits
}

// dedupeTieredCaching keeps one cloudflare_argo_tiered_caching per zone when a
// module had both a v4 cloudflare_argo that sets tiered_caching and a v4
// cloudflare_tiered_cache.
//
// Both v4 resources wrote /zones/{zone_id}/argo/tiered_caching, and each is
// migrated to a cloudflare_argo_tiered_caching, so the module would get two v5
// resources for one setting. v4 deprecated cloudflare_argo.tiered_caching in
// favour of cloudflare_tiered_cache, and cache_type also decides the smart
// topology, so the resource derived from cloudflare_tiered_cache is kept:
//
//   - cloudflare_argo with smart_routing and tiered_caching: the generated
//     <name>_tiered resource and its import block are removed.
//   - cloudflare_argo with only tiered_caching: its resource is removed, its
//     moved block is pointed at the kept resource, and the kept resource's
//     import block is removed, because the state now comes from the move.
//
// Two resources manage the same zone when they are in the same directory, with
// the same zone_id expression and the same count or for_each. A
// cloudflare_argo with no match is left as is. When the run has a
// cloudflare_tiered_cache it couldn't be matched to (another module, or a
// different zone_id expression), a warning says the zone may have both.
//
// Terraform rejects two moved blocks with the same to, so only the first
// tiered_caching-only cloudflare_argo per kept resource is moved to it. Any
// other is left as is, with a warning.
//
// Resources in a foo.tf and foo.tofu pair are never loaded together, so each
// copy is matched only with resources that some CLI loads next to it. When
// both CLIs load the cloudflare_argo but only one of the pair has the resource
// it would be merged into, it is left as is, with a warning.
//
// It runs before import blocks are moved out of child modules, so every block
// it edits is still next to its resource. records come from the migrators'
// TieredCachingRecorders. They are drained from every registered migrator, not
// only those --resources selects, and even on a dry run, so none carry over to
// the next run.
func dedupeTieredCaching(log hclog.Logger, cfg config, outputPaths []string, diags hcl.Diagnostics) hcl.Diagnostics {
	var records []transform.TieredCachingRecord
	providers := getProviders()
	for _, m := range providers.GetAllMigrators(cfg.sourceVersion, cfg.targetVersion) {
		if r, ok := m.(transform.TieredCachingRecorder); ok {
			records = append(records, r.TakeTieredCachingRecords()...)
		}
	}
	if cfg.dryRun || len(records) == 0 {
		return diags
	}

	written := map[string]bool{}
	for _, p := range outputPaths {
		written[p] = true
	}

	type entry struct {
		rec  transform.TieredCachingRecord
		path string // output path of rec.File
	}
	byDir := map[string][]entry{}
	for _, r := range records {
		out, err := outputPathFor(cfg, r.File)
		if err != nil || !written[out] {
			continue
		}
		byDir[absDir(out)] = append(byDir[absDir(out)], entry{r, out})
	}

	files := map[string]*tieredCachingFile{}
	load := func(path string) *tieredCachingFile {
		if mf, ok := files[path]; ok {
			return mf
		}
		content, err := os.ReadFile(path)
		if err != nil {
			log.Warn("Failed to read file for tiered caching", "file", path, "error", err)
			files[path] = nil
			return nil
		}
		f, d := hclwrite.ParseConfig(content, path, hcl.InitialPos)
		if d.HasErrors() {
			files[path] = nil
			return nil
		}
		files[path] = &tieredCachingFile{
			migratedFile: &migratedFile{path: path, file: f},
			blank:        handlers.MeasureBlankLines(content),
		}
		return files[path]
	}

	tieredCacheDirs := map[string]bool{} // directories with a cloudflare_tiered_cache
	for dir, entries := range byDir {
		for _, e := range entries {
			if e.rec.ArgoName == "" {
				tieredCacheDirs[displayPath(cfg, dir)] = true
			}
		}
	}

	loadedBy := configfiles.LoadedBy(outputPaths)
	together := func(a, b string) bool { return loadedBy[a]&loadedBy[b] != 0 }

	// claimed maps a kept resource (directory + name) to the cloudflare_argos
	// whose moved blocks now point at it.
	claimed := map[string][]entry{}
	dropped := map[string]bool{} // file + "\x00" + argo name of resolved import warnings
	var out hcl.Diagnostics
	for _, dir := range sortedKeys(byDir) {
		var argos, owners []entry
		for _, e := range byDir[dir] {
			if e.rec.ArgoName != "" {
				argos = append(argos, e)
			} else {
				owners = append(owners, e)
			}
		}
		sort.SliceStable(owners, func(i, j int) bool { return owners[i].rec.Name < owners[j].rec.Name })

		for _, a := range argos {
			var owner *entry
			var ownerFiles []string // more than one when the kept resource is in a pair
			var covered configfiles.CLI
			var keptValue string // the copy that conflicts with the argo value, if any does
			for i := range owners {
				o := owners[i]
				if o.rec.ZoneID != a.rec.ZoneID || o.rec.Iteration != a.rec.Iteration || !together(a.path, o.path) {
					continue
				}
				if owner == nil {
					owner = &o
				}
				if o.rec.Name == owner.rec.Name {
					ownerFiles = append(ownerFiles, o.path)
					covered |= loadedBy[o.path]
					if keptValue == "" || keptValue == a.rec.Value {
						keptValue = o.rec.Value
					}
				}
			}
			argoAddr := argoTieredCachingType + "." + a.rec.Name
			if owner == nil {
				if len(tieredCacheDirs) > 0 {
					out = append(out, &hcl.Diagnostic{
						Severity: hcl.DiagWarning,
						Summary:  fmt.Sprintf("Check for a second tiered caching resource for cloudflare_argo.%s", a.rec.ArgoName),
						Detail: fmt.Sprintf("cloudflare_argo.%s sets tiered_caching, which is now %s. In v4, "+
							"cloudflare_tiered_cache wrote the same setting, and it is migrated to a "+
							"cloudflare_argo_tiered_caching too. This run migrated cloudflare_tiered_cache in:\n\n  %s\n\n"+
							"but none in %s with the same zone_id and count/for_each. If one of them manages the "+
							"same zone, keep only one cloudflare_argo_tiered_caching for it: remove %s (and its "+
							"import or moved block).",
							a.rec.ArgoName, argoAddr, strings.Join(sortedKeys(tieredCacheDirs), "\n  "),
							displayPath(cfg, dir), argoAddr),
					})
				}
				continue
			}

			ownerAddr := argoTieredCachingType + "." + owner.rec.Name
			if configfiles.Paired(loadedBy, owner.path) && loadedBy[a.path]&^covered != 0 {
				out = append(out, &hcl.Diagnostic{
					Severity: hcl.DiagWarning,
					Summary:  fmt.Sprintf("Check for a second tiered caching resource for cloudflare_argo.%s", a.rec.ArgoName),
					Detail: fmt.Sprintf("%s and %s both manage tiered caching for zone_id = %s. They were not merged, "+
						"because %s is only in %s and not in the .tf or .tofu file of the same name, so one of "+
						"Terraform and OpenTofu would be left without the resource. Make the two files match, "+
						"then keep only one cloudflare_argo_tiered_caching for the zone.",
						argoAddr, ownerAddr, a.rec.ZoneID, ownerAddr, displayPath(cfg, owner.path)),
				})
				continue
			}
			ownerKey := dir + "\x00" + owner.rec.Name
			first := ""
			for _, c := range claimed[ownerKey] {
				if together(a.path, c.path) {
					first = c.rec.ArgoName
					break
				}
			}
			if first != "" && a.rec.Moved {
				out = append(out, &hcl.Diagnostic{
					Severity: hcl.DiagWarning,
					Summary:  fmt.Sprintf("Action required: second tiered caching resource for cloudflare_argo.%s", a.rec.ArgoName),
					Detail: fmt.Sprintf("cloudflare_argo.%s and cloudflare_argo.%s both set tiered_caching for "+
						"zone_id = %s, which cloudflare_tiered_cache.%s also manages. The moved block from "+
						"cloudflare_argo.%s now points at %s, and Terraform rejects two moved blocks with the "+
						"same to, so %s was left as is. Remove it and replace its moved block with a removed "+
						"block, or remove cloudflare_argo.%s from the v4 configuration and state first.",
						first, a.rec.ArgoName, a.rec.ZoneID, owner.rec.Name, first, ownerAddr, argoAddr,
						a.rec.ArgoName),
				})
				continue
			}
			af, of := load(a.path), load(owner.path)
			if af == nil || of == nil {
				continue
			}
			if !removeArgoTieredCaching(af.migratedFile, a.rec.Name, a.rec.Value, owner.rec.Value) {
				log.Debug("Generated tiered caching resource not found", "file", a.path, "name", a.rec.Name)
				continue
			}
			af.dirty = true

			var how string
			if a.rec.Moved {
				// The argo state now moves to the kept resource, which
				// therefore needs no import.
				retargetMoved(af.migratedFile, "cloudflare_argo."+a.rec.ArgoName, owner.rec.Name)
				for _, p := range ownerFiles {
					if of := load(p); of != nil {
						removeImportTo(of.migratedFile, ownerAddr)
						of.dirty = true
					}
				}
				claimed[ownerKey] = append(claimed[ownerKey], a)
				how = fmt.Sprintf("The moved block from cloudflare_argo.%s now points at %s, and the import "+
					"block for %s was removed, because its state comes from the move.",
					a.rec.ArgoName, ownerAddr, ownerAddr)
			} else {
				removeImportTo(af.migratedFile, argoAddr)
				dropped[a.rec.File+"\x00"+a.rec.ArgoName] = true
				how = fmt.Sprintf("%s and its import block were removed. cloudflare_argo.%s still "+
					"becomes cloudflare_argo_smart_routing.%s.", argoAddr, a.rec.ArgoName, a.rec.ArgoName)
			}

			detail := fmt.Sprintf("cloudflare_argo.%s (tiered_caching) and cloudflare_tiered_cache.%s both "+
				"managed tiered caching for zone_id = %s, and both were migrated to "+
				"cloudflare_argo_tiered_caching. Only %s, derived from cloudflare_tiered_cache, is kept, so "+
				"the setting has one owner. %s",
				a.rec.ArgoName, owner.rec.Name, a.rec.ZoneID, ownerAddr, how)
			summary := fmt.Sprintf("Merged duplicate tiered caching resource for cloudflare_argo.%s", a.rec.ArgoName)
			if a.rec.Value != keptValue {
				summary = fmt.Sprintf("Action required: conflicting tiered caching for cloudflare_argo.%s", a.rec.ArgoName)
				detail += fmt.Sprintf("\n\nThe two disagreed: cloudflare_argo.%s had tiered_caching = %s, and "+
					"cloudflare_tiered_cache.%s implies value = %s. %s keeps value = %s. In v4 each apply "+
					"overwrote the other, so the zone has whichever applied last. Check that %s is the "+
					"value you want before applying.",
					a.rec.ArgoName, a.rec.Value, owner.rec.Name, keptValue, ownerAddr, keptValue,
					keptValue)
			}
			out = append(out, &hcl.Diagnostic{Severity: hcl.DiagWarning, Summary: summary, Detail: detail})
		}
	}

	for _, path := range sortedKeys(files) {
		mf := files[path]
		if mf == nil || !mf.dirty {
			continue
		}
		// RemoveBlock leaves the blank lines around a block behind.
		content := handlers.CollapseBlankLines(hclwrite.Format(mf.file.Bytes()), mf.blank)
		if err := os.WriteFile(mf.path, content, 0o644); err != nil {
			out = append(out, &hcl.Diagnostic{Severity: hcl.DiagError, Summary: "Failed to write " + mf.path, Detail: err.Error()})
		}
	}

	kept := diags[:0:0]
	for _, d := range diags {
		if d.Subject != nil && isArgoImportWarning(d, dropped) {
			continue
		}
		kept = append(kept, d)
	}
	return append(kept, out...)
}

// isArgoImportWarning reports whether d is the import warning for a
// cloudflare_argo whose tiered caching resource was removed.
func isArgoImportWarning(d *hcl.Diagnostic, dropped map[string]bool) bool {
	for key := range dropped {
		file, name, _ := strings.Cut(key, "\x00")
		if d.Subject.Filename == file && d.Summary == fmt.Sprintf(argo.ImportTieredCachingSummary, name) {
			return true
		}
	}
	return false
}

// removeArgoTieredCaching removes the cloudflare_argo_tiered_caching named name
// from mf. When the kept resource has the same name in the same file, the
// argo-derived block is told apart by its value: the one whose value is not
// keepValue is removed, or the last one when both match.
func removeArgoTieredCaching(mf *migratedFile, name, argoValue, keepValue string) bool {
	var matches []*hclwrite.Block
	for _, b := range mf.file.Body().Blocks() {
		if b.Type() == "resource" && len(b.Labels()) == 2 &&
			b.Labels()[0] == argoTieredCachingType && b.Labels()[1] == name {
			matches = append(matches, b)
		}
	}
	if len(matches) == 0 {
		return false
	}
	target := matches[len(matches)-1]
	if len(matches) > 1 && argoValue != keepValue {
		for _, b := range matches {
			if transform.AttributeText(b.Body(), "value") == argoValue {
				target = b
				break
			}
		}
	}
	mf.file.Body().RemoveBlock(target)
	return true
}

// removeImportTo removes the import blocks in mf whose to is addr.
func removeImportTo(mf *migratedFile, addr string) {
	for _, b := range mf.file.Body().Blocks() {
		if b.Type() == "import" && transform.AttributeText(b.Body(), "to") == addr {
			mf.file.Body().RemoveBlock(b)
		}
	}
}

// retargetMoved points the moved blocks in mf whose from is from at the
// cloudflare_argo_tiered_caching named toName.
func retargetMoved(mf *migratedFile, from, toName string) {
	for _, b := range mf.file.Body().Blocks() {
		if b.Type() == "moved" && transform.AttributeText(b.Body(), "from") == from {
			b.Body().SetAttributeRaw("to", tfhcl.BuildResourceReference(argoTieredCachingType, toName))
		}
	}
}
