package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// v5 has no cname, and its value was the ID plus a suffix. A bare .id would
// validate and be wrong, so compare each rewritten line exactly.
func TestTunnelCnameReferences(t *testing.T) {
	const tun = "cloudflare_zero_trust_tunnel_cloudflared"
	const header = `resource "cloudflare_zero_trust_tunnel_cloudflared" "one" {}
resource "cloudflare_tunnel" "old" {}
resource "cloudflare_zero_trust_tunnel_cloudflared" "many" {
  for_each = var.names
}
`
	for _, tc := range []struct{ name, in, want string }{
		{"direct", tun + `.one.cname`, `"${` + tun + `.one.id}.cfargotunnel.com"`},
		{"deprecated type name", `cloudflare_tunnel.old.cname`, `"${` + tun + `.old.id}.cfargotunnel.com"`},
		{"string key", tun + `.many["a"].cname`, `"${` + tun + `.many["a"].id}.cfargotunnel.com"`},
		{"each.key", tun + `.many[each.key].cname`, `"${` + tun + `.many[each.key].id}.cfargotunnel.com"`},
		{"variable key", tun + `.many[var.i].cname`, `"${` + tun + `.many[var.i].id}.cfargotunnel.com"`},
		{"whole template", `"${` + tun + `.one.cname}"`, `"${` + tun + `.one.id}.cfargotunnel.com"`},
		{"spaced template", `"${ ` + tun + `.one.cname }"`, `"${ ` + tun + `.one.id }.cfargotunnel.com"`},
		{"part of a template", `"a-${` + tun + `.one.cname}/b"`, `"a-${` + tun + `.one.id}.cfargotunnel.com/b"`},
		{"trimmed template", `"${~ ` + tun + `.one.cname ~}"`, `"${~ "${` + tun + `.one.id}.cfargotunnel.com" ~}"`},
		{"call in a template", `"${lower(` + tun + `.one.cname)}"`, `"${lower("${` + tun + `.one.id}.cfargotunnel.com")}"`},
		{"parentheses", `(` + tun + `.one.cname)`, `("${` + tun + `.one.id}.cfargotunnel.com")`},
		{"parenthesized loop variable", `[for t in ` + tun + `.many : (t.cname)]`, `[for t in ` + tun + `.many : ("${t.id}.cfargotunnel.com")]`},
		{"for expression", `[for t in ` + tun + `.many : t.cname]`, `[for t in ` + tun + `.many : "${t.id}.cfargotunnel.com"]`},
		{"two on one line", `[` + tun + `.one.cname, ` + tun + `.many["a"].cname]`, `["${` + tun + `.one.id}.cfargotunnel.com", "${` + tun + `.many["a"].id}.cfargotunnel.com"]`},
		{"other resource", `cloudflare_dns_record.x.cname`, `cloudflare_dns_record.x.cname`},
		{"splat", tun + `.many[*].cname`, tun + `.many[*].cname`},
		{"legacy splat", tun + `.many.*.cname`, tun + `.many.*.cname`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, warned := postprocessOne(t, header+"locals {\n  x = "+tc.in+"\n}\n")
			if want := "  x = " + tc.want + "\n"; !strings.Contains(got, want) {
				t.Errorf("want %q in:\n%s", want, got)
			}
			if wantWarn := strings.Contains(tc.name, "splat"); warned != wantWarn {
				t.Errorf("cname warning = %v, want %v", warned, wantWarn)
			}
		})
	}

	t.Run("each.value", func(t *testing.T) {
		got, warned := postprocessOne(t, header+`resource "cloudflare_dns_record" "r" {
  for_each = cloudflare_zero_trust_tunnel_cloudflared.many
  content  = each.value.cname
}
`)
		if !strings.Contains(got, `content  = "${each.value.id}.cfargotunnel.com"`) || warned {
			t.Errorf("warned = %v, got:\n%s", warned, got)
		}
	})
	t.Run("heredoc", func(t *testing.T) {
		got, _ := postprocessOne(t, header+"locals {\n  x = <<EOT\nhost: ${"+tun+".one.cname}\nEOT\n}\n")
		if !strings.Contains(got, "host: ${"+tun+".one.id}.cfargotunnel.com\n") {
			t.Errorf("got:\n%s", got)
		}
	})
	t.Run("second run changes nothing", func(t *testing.T) {
		first, _ := postprocessOne(t, header+"locals {\n  x = "+tun+".one.cname\n}\n")
		if second, _ := postprocessOne(t, first); second != first {
			t.Errorf("second run changed the file:\n%s", second)
		}
	})
}

// postprocessOne runs postprocessing on a single file, and reports whether it
// warned about a cname reference. The result has to parse.
func postprocessOne(t *testing.T, input string) (string, bool) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "main.tf")
	if err := os.WriteFile(path, []byte(input), 0o644); err != nil {
		t.Fatal(err)
	}
	diags, err := applyGlobalPostprocessing(newTestLogger(), config{configDir: dir, sourceVersion: "v4", targetVersion: "v5"}, []string{path})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, d := hclsyntax.ParseConfig(got, path, hcl.InitialPos); d.HasErrors() {
		t.Fatalf("output doesn't parse: %v\n%s", d, got)
	}
	warned := false
	for _, d := range diags {
		warned = warned || strings.Contains(d.Summary, "cname")
	}
	return string(got), warned
}
