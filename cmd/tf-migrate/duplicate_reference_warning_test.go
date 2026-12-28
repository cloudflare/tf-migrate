package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The cron trigger migrator is registered under both v4 names, so it's collected twice. Each reference
// must still be reported once.
func TestReferenceWarningsAreNotDuplicated(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.tf")
	input := `resource "cloudflare_workers_cron_trigger" "a" {
  account_id  = var.account_id
  script_name = "worker"
  schedules   = [{ cron = "*/5 * * * *" }]
}

output "schedules" { value = cloudflare_workers_cron_trigger.a.schedules }
`
	if err := os.WriteFile(path, []byte(input), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config{configDir: dir, sourceVersion: "v4", targetVersion: "v5"}
	diags, err := applyGlobalPostprocessing(newTestLogger(), cfg, []string{path})
	if err != nil {
		t.Fatalf("applyGlobalPostprocessing failed: %v", err)
	}
	count := 0
	for _, d := range diags {
		if strings.HasPrefix(d.Summary, "Review changed attribute reference: cloudflare_workers_cron_trigger") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("want one warning for one reference, got %d: %v", count, diags)
	}
}
