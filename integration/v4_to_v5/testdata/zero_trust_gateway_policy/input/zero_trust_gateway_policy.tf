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

# Resource-specific variables with defaults
variable "policy_prefix" {
  type    = string
  default = "test"
}

variable "enable_security_policies" {
  type    = bool
  default = true
}

variable "policy_configs" {
  type = map(object({
    action      = string
    precedence  = number
    description = string
  }))
  default = {
    allow_internal = {
      action      = "allow"
      precedence  = 100
      description = "Allow internal traffic"
    }
    block_malware = {
      action      = "block"
      precedence  = 200
      description = "Block known malware domains"
    }
    audit_api = {
      action      = "allow"
      precedence  = 300
      description = "Audit API traffic"
    }
  }
}

# Locals with multiple values
locals {
  name_prefix               = "cftftest"
  common_account_id         = var.cloudflare_account_id
  policy_name_prefix        = "${local.name_prefix}-${var.policy_prefix}-policy"
  dns_filter                = ["dns"]
  http_filter               = ["http"]
  l4_filter                 = ["l4"]
  common_traffic_expression = "any(dns.domains[*] == \"cf-tf-test.com\")"
  block_reason              = "Access blocked by company policy - ${var.policy_prefix}"
}

# ============================================================================
# Pattern Group 1: Basic Resources (Edge Cases)
# ============================================================================

# 1. Minimal gateway policy
resource "cloudflare_teams_rule" "minimal" {
  account_id  = local.common_account_id
  name        = "${local.name_prefix} Minimal Policy"
  description = "Basic block policy"
  precedence  = 100
  action      = "block"
  filters     = local.dns_filter
  traffic     = local.common_traffic_expression
}

# 2. Maximal policy with all settings
resource "cloudflare_teams_rule" "maximal" {
  account_id  = var.cloudflare_account_id
  name        = "${local.policy_name_prefix}-maximal"
  description = "Policy with DNS override settings"
  precedence  = 150
  action      = "override"
  enabled     = true
  filters     = local.dns_filter
  traffic     = "any(dns.domains[*] in {\"example.com\" \"test.com\"})"

  rule_settings {
    override_ips = ["1.1.1.1", "1.0.0.1"]
  }
}

# 3. Policy with rule_settings and field renames
resource "cloudflare_teams_rule" "with_settings" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} Override Policy with Settings"
  description = "Policy with DNS override settings"
  precedence  = 200
  action      = "override"
  enabled     = true
  filters     = ["dns"]
  traffic     = "any(dns.domains[*] in {\"example.com\" \"test.com\"})"

  rule_settings {
    override_ips = ["1.1.1.1", "1.0.0.1"]
  }
}

# 4. Policy with nested blocks requiring transformation
resource "cloudflare_teams_rule" "with_nested_blocks" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} L4 Override Policy"
  description = "Policy with L4 override and notification"
  precedence  = 300
  action      = "l4_override"
  enabled     = true
  filters     = local.l4_filter
  traffic     = "net.dst.ip == 93.184.216.34"

  rule_settings {
    l4override {
      ip   = "192.168.1.100"
      port = 8080
    }
  }
}

# 5. Complex policy with multiple nested structures
resource "cloudflare_teams_rule" "complex" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} Complex Policy"
  description = "Policy with many nested settings"
  precedence  = 400
  action      = "allow"
  enabled     = true
  filters     = local.http_filter
  traffic     = "http.request.uri matches \".*api.*\""

  rule_settings {
    audit_ssh {
      command_logging = true
    }

    check_session {
      enforce  = true
      duration = "24h"
    }

    biso_admin_controls {
      version          = "v1"
      disable_printing = true
      disable_download = true
    }

    payload_log {
      enabled = true
    }
  }
}

# 6. Simple allow policy for testing rule_settings
resource "cloudflare_teams_rule" "simple_resolver" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} Simple Allow Policy"
  description = "Simple allow policy with settings"
  precedence  = 500
  action      = "allow"
  enabled     = true
  filters     = ["dns"]
  traffic     = "any(dns.domains[*] == \"allowed.cf-tf-test.com\")"

  rule_settings {
    block_page_enabled = false
  }
}

# ============================================================================
# Pattern Group 2: for_each with Maps
# ============================================================================

# 7-9. Resources created with for_each over map
resource "cloudflare_teams_rule" "policy_configs" {
  for_each = var.policy_configs

  account_id  = var.cloudflare_account_id
  name        = "${local.policy_name_prefix}-${each.key}"
  description = each.value.description
  precedence  = each.value.precedence + 5000 # Add offset to avoid conflicts
  action      = each.value.action
  enabled     = true
  filters     = ["dns"]
  traffic     = "any(dns.domains[*] == \"${each.key}.cf-tf-test.com\")"
}

# ============================================================================
# Pattern Group 3: for_each with Sets
# ============================================================================

# 10-13. Resources created with for_each over set
resource "cloudflare_teams_rule" "environment_policies" {
  for_each = toset(["staging", "production", "development", "testing"])

  account_id  = var.cloudflare_account_id
  name        = "${local.policy_name_prefix}-${each.value}"
  description = "Policy for ${each.value} environment"
  precedence  = 600 + index(["staging", "production", "development", "testing"], each.value)
  action      = "allow"
  enabled     = true
  filters     = ["dns"]
  traffic     = "any(dns.domains[*] == \"${each.value}.cf-tf-test.com\")"
}

# ============================================================================
# Pattern Group 4: count-based Resources
# ============================================================================

# 14-16. Resources created with count
resource "cloudflare_teams_rule" "tiered_policies" {
  count = 3

  account_id  = var.cloudflare_account_id
  name        = "${local.policy_name_prefix}-tier-${count.index}"
  description = "Tier ${count.index} policy"
  precedence  = 700 + (count.index * 10)
  action      = count.index == 0 ? "block" : "allow"
  enabled     = true
  filters     = ["dns"]
  traffic     = "any(dns.domains[*] == \"tier${count.index}.cf-tf-test.com\")"
}

# ============================================================================
# Pattern Group 5: Conditional Creation
# ============================================================================

# 17. Conditionally created policy
resource "cloudflare_teams_rule" "conditional_enabled" {
  count = var.enable_security_policies ? 1 : 0

  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} Security Policy - Enabled"
  description = "This policy is conditionally created"
  precedence  = 800
  action      = "block"
  enabled     = true
  filters     = ["dns"]
  traffic     = "any(dns.domains[*] in {\"malware.cf-tf-test.com\" \"phishing.cf-tf-test.com\"})"

  rule_settings {
    block_page_enabled = true
    block_page_reason  = "This domain is blocked for security reasons"
  }
}

# 18. Conditionally not created policy
resource "cloudflare_teams_rule" "conditional_disabled" {
  count = var.enable_security_policies ? 0 : 1

  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} Security Policy - Disabled"
  description = "This policy is conditionally not created"
  precedence  = 900
  action      = "allow"
  enabled     = false
  filters     = ["dns"]
  traffic     = "any(dns.domains[*] == \"insecure.cf-tf-test.com\")"
}

# ============================================================================
# Pattern Group 6: Terraform Functions
# ============================================================================

# 19. Policy using join() function
resource "cloudflare_teams_rule" "with_join" {
  account_id  = var.cloudflare_account_id
  name        = join("-", [local.policy_name_prefix, "joined", "policy"])
  description = "Policy created with join function"
  precedence  = 1000
  action      = "allow"
  enabled     = true
  filters     = ["dns"]
  traffic     = "any(dns.domains[*] == \"${join(".", ["subdomain", "example", "com"])}\")"
}

# 20. Policy using string interpolation
resource "cloudflare_teams_rule" "with_interpolation" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} Policy for account ${var.cloudflare_account_id}"
  description = "Description with ${local.policy_name_prefix} interpolation"
  precedence  = 1200
  action      = "allow"
  enabled     = true
  filters     = ["http"]
  traffic     = "http.request.host == \"${var.policy_prefix}.cf-tf-test.com\""
}

# ============================================================================
# Pattern Group 7: Lifecycle Meta-Arguments
# ============================================================================

# 21. Policy with lifecycle block
resource "cloudflare_teams_rule" "with_lifecycle" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} Protected Policy"
  description = "Policy with lifecycle settings"
  precedence  = 1210
  action      = "block"
  enabled     = true
  filters     = ["dns"]
  traffic     = "any(dns.domains[*] == \"protected.cf-tf-test.com\")"

  lifecycle {
    create_before_destroy = true
    ignore_changes        = [description]
  }
}

# 22. Policy with prevent_destroy (set to false for testing)
resource "cloudflare_teams_rule" "with_prevent_destroy" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} Important Policy"
  description = "Critical policy"
  precedence  = 1300
  action      = "block"
  enabled     = true
  filters     = ["dns"]
  traffic     = "any(dns.domains[*] == \"critical.cf-tf-test.com\")"

  lifecycle {
    prevent_destroy = false # Set to false for testing
  }

  rule_settings {
    block_page_enabled = true
    block_page_reason  = "Critical domain blocked"
  }
}

# ============================================================================
# Pattern Group 8: Additional Edge Cases & Action Types
# ============================================================================

# 23. L4 Override policy with specific settings
resource "cloudflare_teams_rule" "l4_override_detailed" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} L4 Override Detailed"
  description = "Detailed L4 override configuration"
  precedence  = 1400
  action      = "l4_override"
  enabled     = true
  filters     = ["l4"]
  traffic     = "net.dst.ip == 203.0.113.1"

  rule_settings {
    l4override {
      ip   = "10.0.0.1"
      port = 9090
    }
  }
}

# 24. Policy with audit SSH settings
resource "cloudflare_teams_rule" "with_audit_ssh" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} SSH Audit Policy"
  description = "Policy with SSH auditing enabled"
  precedence  = 1500
  action      = "allow"
  enabled     = true
  filters     = ["l4"]
  traffic     = "net.dst.port == 22"

  rule_settings {
    audit_ssh {
      command_logging = true
    }
  }
}

# 25. Policy with check_session settings
resource "cloudflare_teams_rule" "with_check_session" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} Session Check Policy"
  description = "Policy with session validation"
  precedence  = 1600
  action      = "allow"
  enabled     = true
  filters     = ["http"]
  traffic     = "http.request.host == \"secure.cf-tf-test.com\""

  rule_settings {
    check_session {
      enforce  = true
      duration = "12h"
    }
  }
}

# 26. Policy with BISO admin controls
resource "cloudflare_teams_rule" "with_biso" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} BISO Controls Policy"
  description = "Policy with browser isolation controls"
  precedence  = 1700
  action      = "isolate"
  enabled     = true
  filters     = ["http"]
  traffic     = "http.request.host == \"isolated.cf-tf-test.com\""

  rule_settings {
    biso_admin_controls {
      version          = "v2"
      disable_printing = true
      disable_download = true
    }
  }
}

# 27. Policy with payload logging
resource "cloudflare_teams_rule" "with_payload_log" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} Payload Logging Policy"
  description = "Policy with payload logging enabled"
  precedence  = 1800
  action      = "allow"
  enabled     = true
  filters     = ["http"]
  traffic     = "http.request.uri matches \".*/api/.*\""

  rule_settings {
    payload_log {
      enabled = true
    }
  }
}

# 28. Policy with override IPs
resource "cloudflare_teams_rule" "with_override_ips" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} DNS Override Policy"
  description = "Policy with custom DNS servers"
  precedence  = 1900
  action      = "override"
  enabled     = true
  filters     = ["dns"]
  traffic     = "any(dns.domains[*] == \"override.cf-tf-test.com\")"

  rule_settings {
    override_ips  = ["1.1.1.1", "8.8.8.8", "9.9.9.9"]
    ip_categories = false
  }
}

# Total: 28 base resources + 3 from for_each map + 4 from for_each set + 3 from count = 38 instances

# ============================================================================
# BUGS-2007: Already-v5-named resources with block syntax not converted
# These resources already have the v5 name but rule_settings and nested
# blocks are still in v4 block syntax — tf-migrate must still convert them.
# ============================================================================

# Already v5-named: rule_settings with flat attrs (block_page_reason rename needed)
resource "cloudflare_zero_trust_gateway_policy" "bugs2007_block" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} BUGS-2007 Block Policy"
  description = "BUGS-2007 block policy with block_page_reason"
  action      = "block"
  precedence  = 2000
  filters     = local.dns_filter
  traffic     = local.common_traffic_expression

  rule_settings {
    block_page_enabled = true
    block_page_reason  = "Access denied by policy"
  }
}

# Already v5-named: rule_settings with nested notification_settings
resource "cloudflare_zero_trust_gateway_policy" "bugs2007_notification" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} BUGS-2007 Notify Policy"
  description = "BUGS-2007 policy with notification_settings"
  action      = "block"
  precedence  = 2100
  filters     = local.dns_filter
  traffic     = local.common_traffic_expression

  rule_settings {
    notification_settings {
      enabled = true
      message = "You have been blocked"
    }
  }
}

# Already v5-named: rule_settings with nested l4override
resource "cloudflare_zero_trust_gateway_policy" "bugs2007_l4" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} BUGS-2007 L4 Policy"
  description = "BUGS-2007 policy with l4override"
  action      = "l4_override"
  precedence  = 2200
  filters     = local.l4_filter
  traffic     = "net.dst.ip == 93.184.216.34"

  rule_settings {
    l4override {
      ip   = "10.0.0.1"
      port = 8080
    }
  }
}

# Nested dns_resolvers should be preserved during block->attribute conversion
resource "cloudflare_teams_rule" "with_dns_resolvers_nested" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} DNS Resolvers Nested"
  description = "Policy with nested dns_resolvers fields"
  action      = "block"
  precedence  = 2300
  filters     = local.dns_filter
  traffic     = local.common_traffic_expression

  rule_settings {
    dns_resolvers {
      ipv4 {
        ip                            = "1.1.1.1"
        route_through_private_network = true
      }
    }
  }
}

# add_headers maps each header to a string in v4 and to a list in v5
resource "cloudflare_teams_rule" "cftftest_add_headers" {
  account_id  = var.cloudflare_account_id
  name        = "${local.name_prefix} add_headers Policy"
  description = "Allow policy that adds request headers"
  action      = "allow"
  precedence  = 2400
  filters     = ["http"]
  traffic     = "http.request.uri matches \".*cftftest.*\""

  rule_settings {
    add_headers = {
      "X-Cftftest-Team" = "platform"
      "X-Cftftest-Env"  = "test"
    }
  }
}
