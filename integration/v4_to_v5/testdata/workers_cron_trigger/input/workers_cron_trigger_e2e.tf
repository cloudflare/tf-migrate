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
  account_id = var.cloudflare_account_id
  name       = "cftftest-cron-legacy"
  content    = local.cftftest_cron_content
}

resource "cloudflare_workers_script" "cftftest_cron_current" {
  account_id = var.cloudflare_account_id
  name       = "cftftest-cron-current"
  content    = local.cftftest_cron_content
}

resource "cloudflare_worker_cron_trigger" "cftftest_legacy" {
  account_id  = var.cloudflare_account_id
  script_name = "cftftest-cron-legacy"
  schedules   = ["*/30 * * * *"]
  depends_on  = [cloudflare_workers_script.cftftest_cron_legacy]
}

resource "cloudflare_workers_cron_trigger" "cftftest_current" {
  account_id  = var.cloudflare_account_id
  script_name = "cftftest-cron-current"
  schedules   = ["0 3 * * *", "0 0 * * MON"]
  depends_on  = [cloudflare_workers_script.cftftest_cron_current]
}
