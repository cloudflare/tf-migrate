# E2E test for email_routing_rule migration.
#
# A forward action needs a verified destination address and a worker action
# needs a Worker, so the E2E rules only use the drop action. The other actions
# are tested in the integration test (email_routing_rule.tf), which only
# validates config transformation.

variable "cloudflare_account_id" {
  description = "Cloudflare account ID"
  type        = string
}

variable "cloudflare_zone_id" {
  description = "Cloudflare zone ID"
  type        = string
}

variable "cloudflare_domain" {
  description = "Cloudflare domain for testing"
  type        = string
}

locals {
  name_prefix = "cftftest"
}

resource "cloudflare_email_routing_rule" "cftftest_drop" {
  zone_id  = var.cloudflare_zone_id
  name     = "${local.name_prefix}-drop"
  enabled  = true
  priority = 10

  matcher {
    type  = "literal"
    field = "to"
    value = "cftftest-drop@${var.cloudflare_domain}"
  }

  action {
    type = "drop"
  }
}

resource "cloudflare_email_routing_rule" "cftftest_map" {
  for_each = toset(["sales", "support"])

  zone_id = var.cloudflare_zone_id
  name    = "${local.name_prefix}-${each.key}"
  # v4 declares enabled as optional but not computed, so leaving it out fails
  # the v4 apply with "inconsistent result": the API returns true.
  enabled = true

  matcher {
    type  = "literal"
    field = "to"
    value = "cftftest-${each.key}@${var.cloudflare_domain}"
  }

  action {
    type = "drop"
  }
}
