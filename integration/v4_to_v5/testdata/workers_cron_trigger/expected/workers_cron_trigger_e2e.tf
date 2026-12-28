# E2E test for cloudflare_workers_cron_trigger (v4 -> v5).
# A cron trigger replaces every schedule on its script, so each trigger gets
# its own Worker: one under the deprecated singular v4 name, one under the
# current name.

variable "cloudflare_account_id" {
  type = string
}

variable "cloudflare_zone_id" {
  type = string
}

variable "cloudflare_domain" {
  type = string
}

locals {
  cftftest_cron_content = "addEventListener('scheduled', event => { event.waitUntil(Promise.resolve()) })"
}

resource "cloudflare_workers_script" "cftftest_cron_legacy" {
  account_id  = var.cloudflare_account_id
  content     = local.cftftest_cron_content
  script_name = "cftftest-cron-legacy"
}

resource "cloudflare_workers_script" "cftftest_cron_current" {
  account_id  = var.cloudflare_account_id
  content     = local.cftftest_cron_content
  script_name = "cftftest-cron-current"
}

resource "cloudflare_workers_cron_trigger" "cftftest_legacy" {
  account_id  = var.cloudflare_account_id
  script_name = "cftftest-cron-legacy"
  schedules = [
    { cron = "*/30 * * * *" }
  ]
  depends_on = [cloudflare_workers_script.cftftest_cron_legacy]
}

moved {
  from = cloudflare_worker_cron_trigger.cftftest_legacy
  to   = cloudflare_workers_cron_trigger.cftftest_legacy
}

resource "cloudflare_workers_cron_trigger" "cftftest_current" {
  account_id  = var.cloudflare_account_id
  script_name = "cftftest-cron-current"
  schedules = [
    { cron = "0 3 * * *" },
    { cron = "0 0 * * MON" }
  ]
  depends_on = [cloudflare_workers_script.cftftest_cron_current]
}
