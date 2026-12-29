package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal/transform"
	tfhcl "github.com/cloudflare/tf-migrate/internal/transform/hcl"
)

// replaceAttributesWithDataSources rewrites <type>.<name>.<attr> to the data
// source that holds the value in v5, and adds that data source after the
// resource. It handles references that name the resource, with or without an
// index. It leaves splats, loop variables, and resources it can't find for the
// invalid reference scan to report.
//
// shortcut: files shared through symlinks are skipped, since the resource and
// its references can then be in different modules. Upgrade if anyone hits it.
func replaceAttributesWithDataSources(log hclog.Logger, outputPaths []string, sources []transform.AttributeDataSource, aliases map[string][]string) (hcl.Diagnostics, error) {
	var diags hcl.Diagnostics
	byDir := make(map[string][]string)
	for _, p := range outputPaths {
		if len(aliases[p]) == 0 {
			byDir[filepath.Dir(p)] = append(byDir[filepath.Dir(p)], p)
		}
	}
	dirs := make([]string, 0, len(byDir))
	for dir := range byDir {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	for _, dir := range dirs {
		for _, src := range sources {
			d, err := replaceInModule(log, byDir[dir], src)
			diags = append(diags, d...)
			if err != nil {
				return diags, err
			}
		}
	}
	return diags, nil
}

type textEdit struct {
	start, end int
	text       string
}

func replaceInModule(log hclog.Logger, paths []string, src transform.AttributeDataSource) (hcl.Diagnostics, error) {
	type declared struct {
		path  string
		block *hclsyntax.Block
	}
	contents := make(map[string][]byte)
	bodies := make(map[string]*hclsyntax.Body)
	resources := make(map[string]declared)
	existing := make(map[string]declared)
	for _, p := range paths {
		content, err := os.ReadFile(p)
		if err != nil {
			log.Warn("Failed to read file for data source rewrites", "file", p, "error", err)
			continue
		}
		body, ok := parseSyntaxBody(log, content, p)
		if !ok {
			continue
		}
		contents[p], bodies[p] = content, body
		for _, b := range body.Blocks {
			switch {
			case len(b.Labels) != 2:
			case b.Type == "resource" && b.Labels[0] == src.ResourceType:
				resources[b.Labels[1]] = declared{p, b}
			case b.Type == "data" && b.Labels[0] == src.DataSource:
				existing[b.Labels[1]] = declared{p, b}
			}
		}
	}

	attrText := func(d declared, name string) string {
		attr, ok := d.block.Body.Attributes[name]
		if !ok {
			return ""
		}
		return string(attr.Expr.Range().SliceBytes(contents[d.path]))
	}
	// instance is how the data source refers to the resource it reads.
	instance := func(name string) (ref, repeat string) {
		addr := src.ResourceType + "." + name
		switch attrs := resources[name].block.Body.Attributes; {
		case attrs["for_each"] != nil:
			return "each.value", "for_each = " + addr
		case attrs["count"] != nil:
			return addr + "[count.index]", "count = length(" + addr + ")"
		}
		return addr, ""
	}

	direct := regexp.MustCompile(`(?s)^` + regexp.QuoteMeta(src.ResourceType) + `\.([\w-]+)(\[.+\])?\.` + regexp.QuoteMeta(src.Attribute) + `$`)
	edits := make(map[string][]textEdit)
	var needed []string
	for _, p := range paths {
		if bodies[p] == nil {
			continue
		}
		for _, f := range tfhcl.FindInstanceAttributeReferences(bodies[p], contents[p], []string{src.ResourceType}, nil) {
			m := direct.FindStringSubmatch(string(f.Range.SliceBytes(contents[p])))
			if f.Attribute != src.Attribute || m == nil || m[2] == "[*]" {
				continue
			}
			name, index := m[1], m[2]
			res, ok := resources[name]
			if !ok {
				continue
			}
			ref, repeat := instance(name)
			if (repeat != "") != (index != "") {
				continue // not a reference to one instance
			}
			if have, ok := existing[name]; ok {
				// Only reuse a data source that already reads this resource.
				id := src.Arguments[len(src.Arguments)-1]
				if attrText(have, id[0]) != ref+"."+id[1] {
					continue
				}
			} else if !slices.Contains(needed, name) {
				needed = append(needed, name)
				edits[res.path] = append(edits[res.path], textEdit{
					start: res.block.Range().End.Byte, end: res.block.Range().End.Byte,
					text: dataSourceBlock(src, name, ref, repeat, attrText(res, "provider")),
				})
			}
			edits[p] = append(edits[p], textEdit{f.Range.Start.Byte, f.Range.End.Byte,
				"data." + src.DataSource + "." + name + index + "." + src.DataSourceAttribute})
		}
	}

	for p, fileEdits := range edits {
		content := string(contents[p])
		sort.SliceStable(fileEdits, func(i, j int) bool { return fileEdits[i].start > fileEdits[j].start })
		for _, e := range fileEdits {
			content = content[:e.start] + e.text + content[e.end:]
		}
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			return nil, fmt.Errorf("failed to write updated file %s: %w", p, err)
		}
	}

	var diags hcl.Diagnostics
	for _, name := range needed {
		diags = append(diags, &hcl.Diagnostic{
			Severity: hcl.DiagWarning,
			Summary:  fmt.Sprintf("Added data source: data.%s.%s", src.DataSource, name),
			Detail: fmt.Sprintf("In %s\n\n  v5 has no %s attribute on %s.%s, so tf-migrate added a data source\n  that reads it, and updated the references.\n\n  %s",
				filepath.Base(resources[name].path), src.Attribute, src.ResourceType, name, src.Note),
		})
	}
	return diags, nil
}

func dataSourceBlock(src transform.AttributeDataSource, name, ref, repeat, provider string) string {
	var meta []string
	if repeat != "" {
		meta = append(meta, repeat)
	}
	if provider != "" {
		meta = append(meta, "provider = "+provider)
	}
	for _, arg := range src.Arguments {
		meta = append(meta, arg[0]+" = "+ref+"."+arg[1])
	}
	block := fmt.Sprintf("data %q %q {\n%s\n}", src.DataSource, name, strings.Join(meta, "\n"))
	return "\n\n" + string(hclwrite.Format([]byte(block)))
}
