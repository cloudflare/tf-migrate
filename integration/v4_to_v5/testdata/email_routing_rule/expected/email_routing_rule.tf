# Integration test for email_routing_rule migration (config transformation only).
# The E2E runner uses email_routing_rule_e2e.tf instead.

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

variable "forwards" {
  description = "Local part to destination address"
  type        = map(string)
  default = {
    sales   = "sales-team@example.net"
    support = "support-team@example.net"
  }
}

locals {
  name_prefix = "cftftest"
}

# Literal matcher with a forward action
resource "cloudflare_email_routing_rule" "cftftest_forward" {
  zone_id  = var.cloudflare_zone_id
  name     = "${local.name_prefix}-forward"
  enabled  = true
  priority = 10


  matchers = [
    {
      type  = "literal"
      field = "to"
      value = "info@${var.cloudflare_domain}"
    }
  ]
  actions = [
    {
      type  = "forward"
      value = ["destination@example.net"]
    }
  ]
}

# Literal matcher with a drop action, no optional attributes
resource "cloudflare_email_routing_rule" "cftftest_drop" {
  zone_id = var.cloudflare_zone_id
  name    = "${local.name_prefix}-drop"


  matchers = [
    {
      type  = "literal"
      field = "to"
      value = "spam@${var.cloudflare_domain}"
    }
  ]
  actions = [
    {
      type = "drop"
    }
  ]
}

# Worker action, disabled rule
resource "cloudflare_email_routing_rule" "cftftest_worker" {
  zone_id = var.cloudflare_zone_id
  name    = "${local.name_prefix}-worker"
  enabled = false


  matchers = [
    {
      type  = "literal"
      field = "to"
      value = "worker@${var.cloudflare_domain}"
    }
  ]
  actions = [
    {
      type  = "worker"
      value = ["cftftest-email-worker"]
    }
  ]
}

# for_each with a map
resource "cloudflare_email_routing_rule" "cftftest_map" {
  for_each = var.forwards

  zone_id = var.cloudflare_zone_id
  name    = "${local.name_prefix}-${each.key}"


  matchers = [
    {
      type  = "literal"
      field = "to"
      value = "${each.key}@${var.cloudflare_domain}"
    }
  ]
  actions = [
    {
      type  = "forward"
      value = [each.value]
    }
  ]
}

# Dynamic action block
resource "cloudflare_email_routing_rule" "cftftest_dynamic" {
  zone_id = var.cloudflare_zone_id
  name    = "${local.name_prefix}-dynamic"


  matchers = [
    {
      type  = "literal"
      field = "to"
      value = "dynamic@${var.cloudflare_domain}"
    }
  ]
  actions = [for k, v in ["dynamic-destination@example.net"] : {
    type  = "forward"
    value = [v]
  }]
}

# Catch-all rule, handled by the same migrator
resource "cloudflare_email_routing_catch_all" "cftftest_catch_all" {
  zone_id = var.cloudflare_zone_id
  name    = "${local.name_prefix}-catch-all"
  enabled = true


  matchers = [
    {
      type = "all"
    }
  ]
  actions = [
    {
      type  = "forward"
      value = ["destination@example.net"]
    }
  ]
}
