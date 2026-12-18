variable "cloudflare_account_id" {
  type    = string
  default = "f037e56e89293a057740de681ac9abbe"
}

variable "cftftest_networks" {
  type    = list(string)
  default = ["198.51.100.0/24"]
}


output "cftftest_legacy_doh" {
  value = cloudflare_zero_trust_dns_location.cftftest_legacy.doh_subdomain
}

# Deprecated v4 name with networks blocks and a full endpoints block
resource "cloudflare_zero_trust_dns_location" "cftftest_legacy" {
  account_id     = var.cloudflare_account_id
  name           = "cftftest-legacy-location"
  client_default = false
  ecs_support    = true


  networks = [
    {
      network = "192.0.2.0/24"
    },
    {
      network = "203.0.113.0/24"
    }
  ]
  endpoints = {
    ipv4 = {
      enabled = true
    }
    ipv6 = {
      enabled = true
      networks = [
        {
          network = "2001:db8::/48"
        }
      ]
    }
    doh = {
      enabled = true
    }
    dot = {
      enabled = false
    }
  }
}

moved {
  from = cloudflare_teams_location.cftftest_legacy
  to   = cloudflare_zero_trust_dns_location.cftftest_legacy
}

# Current v4 name with networks as an attribute
resource "cloudflare_zero_trust_dns_location" "cftftest_attr" {
  account_id = var.cloudflare_account_id
  name       = "cftftest-attr-location"
  networks   = [{ network = "192.0.2.128/25" }]
}

# Dynamic networks blocks
resource "cloudflare_zero_trust_dns_location" "cftftest_dynamic" {
  account_id = var.cloudflare_account_id
  name       = "cftftest-dynamic-location"

  networks = [for value in var.cftftest_networks : {
    network = value
  }]
}
