variable "cloudflare_account_id" {
  type    = string
  default = "f037e56e89293a057740de681ac9abbe"
}

variable "cftftest_crons" {
  type    = list(string)
  default = ["0 3 * * *"]
}

resource "cloudflare_workers_cron_trigger" "cftftest_literal" {
  account_id  = var.cloudflare_account_id
  script_name = "cftftest-cron-literal"
  schedules   = ["*/5 * * * *", "0 0 * * MON"]
}

# Deprecated singular v4 name: renamed in v5 with a moved block
resource "cloudflare_worker_cron_trigger" "cftftest_legacy" {
  account_id  = var.cloudflare_account_id
  script_name = "cftftest-cron-legacy"
  schedules   = ["*/30 * * * *"]
}

resource "cloudflare_workers_cron_trigger" "cftftest_from_var" {
  account_id  = var.cloudflare_account_id
  script_name = "cftftest-cron-var"
  schedules   = var.cftftest_crons
}

output "cftftest_legacy_script" {
  value = cloudflare_worker_cron_trigger.cftftest_legacy.script_name
}
