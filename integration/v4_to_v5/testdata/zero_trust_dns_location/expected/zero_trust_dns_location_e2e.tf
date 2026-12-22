# E2E test for cloudflare_zero_trust_dns_location (v4 -> v5).
# One location under each v4 name. Networks use documentation ranges.

variable "cloudflare_account_id" {
  type = string
}

variable "cloudflare_zone_id" {
  type = string
}

variable "cloudflare_domain" {
  type = string
}

resource "cloudflare_zero_trust_dns_location" "cftftest_legacy" {
  account_id     = var.cloudflare_account_id
  name           = "cftftest-legacy-location"
  client_default = false

  networks = [
    {
      network = "192.0.2.0/24"
    }
  ]
}

moved {
  from = cloudflare_teams_location.cftftest_legacy
  to   = cloudflare_zero_trust_dns_location.cftftest_legacy
}

resource "cloudflare_zero_trust_dns_location" "cftftest_current" {
  account_id = var.cloudflare_account_id
  name       = "cftftest-current-location"

  endpoints = {
    ipv4 = {
      enabled = true
    }
    ipv6 = {
      enabled = true
    }
    doh = {
      enabled = true
    }
    dot = {
      enabled = true
    }
  }
}
