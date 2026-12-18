package zero_trust_access_application

import (
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal/transform"
)

// A zone-only config may hide account_id in state, which makes v5 replace the
// application, so only that case warns.
func TestAccountIDInStateWarning(t *testing.T) {
	for _, tt := range []struct {
		name, scope string
		wantWarning bool
	}{
		{"zone only", `zone_id = "023e105f4ecef8ad9ca31a8372d0c353"`, true},
		{"account only", `account_id = "f037e56e89293a057740de681ac9abbe"`, false},
		{"zone and account", "zone_id = \"023e105f4ecef8ad9ca31a8372d0c353\"\n  account_id = \"f037e56e89293a057740de681ac9abbe\"", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := "resource \"cloudflare_access_application\" \"app\" {\n  " + tt.scope + "\n  name   = \"app\"\n  domain = \"app.example.com\"\n}\n"
			file, diags := hclwrite.ParseConfig([]byte(src), "main.tf", hcl.InitialPos)
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			ctx := &transform.Context{Filename: "main.tf", CFGFile: file}
			if _, err := (&V4ToV5Migrator{}).TransformConfig(ctx, file.Body().Blocks()[0]); err != nil {
				t.Fatal(err)
			}
			var warnings []*hcl.Diagnostic
			for _, d := range ctx.Diagnostics {
				if strings.Contains(d.Summary, "check account_id in state") {
					warnings = append(warnings, d)
				}
			}
			if !tt.wantWarning {
				if len(warnings) != 0 {
					t.Fatalf("expected no account_id warning, got %+v", warnings)
				}
				return
			}
			if len(warnings) != 1 || warnings[0].Severity != hcl.DiagWarning {
				t.Fatalf("expected one account_id warning, got %+v", ctx.Diagnostics)
			}
			for _, want := range []string{"cloudflare_zero_trust_access_application.app", "terraform state show cloudflare_access_application.app"} {
				if !strings.Contains(warnings[0].Summary+warnings[0].Detail, want) {
					t.Errorf("warning missing %q", want)
				}
			}
		})
	}
}
