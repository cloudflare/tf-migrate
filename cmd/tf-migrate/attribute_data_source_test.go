package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

func TestReplaceTunnelTokenWithDataSource(t *testing.T) {
	const (
		tun  = "cloudflare_zero_trust_tunnel_cloudflared"
		data = "data.cloudflare_zero_trust_tunnel_cloudflared_token"
		one  = `resource "cloudflare_zero_trust_tunnel_cloudflared" "a" {
  account_id = "x"
}
`
		each = `resource "cloudflare_zero_trust_tunnel_cloudflared" "a" {
  for_each = var.names
  provider = cloudflare.alt
}
`
		count = `resource "cloudflare_zero_trust_tunnel_cloudflared" "a" {
  count = 2
}
`
		ownData = `data "cloudflare_zero_trust_tunnel_cloudflared_token" "a" {
  account_id = var.account
  tunnel_id  = `
	)
	local := func(expr string) string { return "locals {\n  x = " + expr + "\n}\n" }

	for _, tc := range []struct {
		name            string
		tunnel, ref     string // separate files
		wantRef         string
		wantData        string // the added block, ignoring whitespace
		wantAdded, warn bool
	}{
		{"one tunnel", one, tun + ".a.tunnel_token", data + ".a.token",
			`data "cloudflare_zero_trust_tunnel_cloudflared_token" "a" {
			  account_id = ` + tun + `.a.account_id
			  tunnel_id = ` + tun + `.a.id }`, true, false},
		{"deprecated type name", one, "cloudflare_tunnel.a.tunnel_token", data + ".a.token", "", true, false},
		{"two references add one data source", one, "[" + tun + ".a.tunnel_token, " + tun + ".a.tunnel_token]", "[" + data + ".a.token, " + data + ".a.token]", "", true, false},
		{"for_each and provider", each, tun + `.a["k"].tunnel_token`, data + `.a["k"].token`,
			`data "cloudflare_zero_trust_tunnel_cloudflared_token" "a" {
			  for_each = ` + tun + `.a
			  provider = cloudflare.alt
			  account_id = each.value.account_id
			  tunnel_id = each.value.id }`, true, false},
		{"count", count, tun + ".a[0].tunnel_token", data + ".a[0].token",
			`data "cloudflare_zero_trust_tunnel_cloudflared_token" "a" {
			  count = length(` + tun + `.a)
			  account_id = ` + tun + `.a[count.index].account_id
			  tunnel_id = ` + tun + `.a[count.index].id }`, true, false},
		{"template", one, `"t=${` + tun + `.a.tunnel_token}"`, `"t=${` + data + `.a.token}"`, "", true, false},
		{"parentheses", one, `(` + tun + `.a.tunnel_token)`, `(` + data + `.a.token)`, "", true, false},
		{"existing data source for this tunnel", one + ownData + tun + ".a.id\n}\n", tun + ".a.tunnel_token", data + ".a.token", "", false, false},
		{"existing data source for another tunnel", one + ownData + "var.other\n}\n", tun + ".a.tunnel_token", tun + ".a.tunnel_token", "", false, true},
		{"splat", count, tun + ".a[*].tunnel_token", tun + ".a[*].tunnel_token", "", false, true},
		{"loop variable", each, "[for t in " + tun + ".a : t.tunnel_token]", "[for t in " + tun + ".a : t.tunnel_token]", "", false, true},
		{"undeclared tunnel", "", tun + ".a.tunnel_token", tun + ".a.tunnel_token", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			paths := []string{filepath.Join(dir, "outputs.tf"), filepath.Join(dir, "tunnel.tf")}
			for i, content := range []string{local(tc.ref), tc.tunnel} {
				if err := os.WriteFile(paths[i], []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			run := func() (refs, tunnel string, added, warned int) {
				diags, err := applyGlobalPostprocessing(newTestLogger(), config{configDir: dir, sourceVersion: "v4", targetVersion: "v5"}, paths)
				if err != nil {
					t.Fatal(err)
				}
				var out [2]string
				for i, p := range paths {
					b, err := os.ReadFile(p)
					if err != nil {
						t.Fatal(err)
					}
					if _, d := hclsyntax.ParseConfig(b, p, hcl.InitialPos); d.HasErrors() {
						t.Fatalf("output doesn't parse: %v\n%s", d, b)
					}
					out[i] = string(b)
				}
				for _, d := range diags {
					if strings.HasPrefix(d.Summary, "Added data source: "+data+".a") && strings.Contains(d.Detail, "Cloudflare Tunnel Write") {
						added++
					}
					if strings.HasPrefix(d.Summary, "Unknown attribute reference: ") {
						warned++
					}
				}
				return out[0], out[1], added, warned
			}

			refs, tunnel, added, warned := run()
			if refs != local(tc.wantRef) {
				t.Errorf("references:\n got %s\nwant %s", refs, local(tc.wantRef))
			}
			squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
			if !strings.Contains(squash(tunnel), squash(tc.wantData)) {
				t.Errorf("missing data source in:\n%s", tunnel)
			}
			if (added == 1) != tc.wantAdded || (warned > 0) != tc.warn {
				t.Errorf("added = %d, warned = %d", added, warned)
			}
			if !tc.wantAdded && tunnel != tc.tunnel {
				t.Errorf("tunnel file changed:\n%s", tunnel)
			}

			refs2, tunnel2, _, _ := run()
			if refs2 != refs || tunnel2 != tunnel {
				t.Errorf("second run changed the files:\n%s\n%s", refs2, tunnel2)
			}
		})
	}
}
