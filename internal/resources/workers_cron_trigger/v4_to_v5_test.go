package workers_cron_trigger

import (
	"testing"

	"github.com/cloudflare/tf-migrate/internal/testhelpers"
	"github.com/cloudflare/tf-migrate/internal/transform"
)

func TestConfigTransformation(t *testing.T) {
	migrator := NewV4ToV5Migrator()

	tests := []testhelpers.ConfigTestCase{
		{
			Name: "literal schedules become cron objects",
			Input: `
resource "cloudflare_workers_cron_trigger" "test" {
  account_id  = "f037e56e89293a057740de681ac9abbe"
  script_name = "my-worker"
  schedules   = ["*/5 * * * *", "0 0 * * MON"]
}`,
			Expected: `
resource "cloudflare_workers_cron_trigger" "test" {
  account_id  = "f037e56e89293a057740de681ac9abbe"
  script_name = "my-worker"
  schedules = [
    { cron = "*/5 * * * *" },
    { cron = "0 0 * * MON" }
  ]
}`,
		},
		{
			Name: "legacy name is renamed with a moved block",
			Input: `
resource "cloudflare_worker_cron_trigger" "legacy" {
  account_id  = var.account_id
  script_name = cloudflare_worker_script.app.name
  schedules   = ["*/30 * * * *"]
}`,
			Expected: `
resource "cloudflare_workers_cron_trigger" "legacy" {
  account_id  = var.account_id
  script_name = cloudflare_worker_script.app.name
  schedules = [
    { cron = "*/30 * * * *" }
  ]
}
moved {
  from = cloudflare_worker_cron_trigger.legacy
  to   = cloudflare_workers_cron_trigger.legacy
}`,
		},
		{
			Name: "variable becomes a for expression",
			Input: `
resource "cloudflare_workers_cron_trigger" "test" {
  account_id  = var.account_id
  script_name = "my-worker"
  schedules   = var.crons
}`,
			Expected: `
resource "cloudflare_workers_cron_trigger" "test" {
  account_id  = var.account_id
  script_name = "my-worker"
  schedules   = [for schedule in var.crons : { cron = schedule }]
}`,
		},
		{
			Name: "list elements can be expressions",
			Input: `
resource "cloudflare_workers_cron_trigger" "test" {
  account_id  = var.account_id
  script_name = "my-worker"
  schedules   = [var.nightly, "0 * * * *"]
}`,
			Expected: `
resource "cloudflare_workers_cron_trigger" "test" {
  account_id  = var.account_id
  script_name = "my-worker"
  schedules = [
    { cron = var.nightly },
    { cron = "0 * * * *" }
  ]
}`,
		},
		{
			Name: "for_each is preserved",
			Input: `
resource "cloudflare_workers_cron_trigger" "each" {
  for_each    = var.workers
  account_id  = var.account_id
  script_name = each.key
  schedules   = each.value
}`,
			Expected: `
resource "cloudflare_workers_cron_trigger" "each" {
  for_each    = var.workers
  account_id  = var.account_id
  script_name = each.key
  schedules   = [for schedule in each.value : { cron = schedule }]
}`,
		},
	}

	testhelpers.RunConfigTransformTests(t, tests, migrator)
}

func TestInvalidAttributeReferences(t *testing.T) {
	refs := NewV4ToV5Migrator().(transform.InvalidAttributeReferenceDetector).GetInvalidAttributeReferences()
	if len(refs) != 1 || refs[0].Attribute != "schedules" || !refs[0].ReviewOnly {
		t.Fatalf("unexpected invalid attribute references: %+v", refs)
	}
}
