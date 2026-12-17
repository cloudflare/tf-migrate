# E2E test for cloudflare_total_tls (v4 -> v5).
# Total TLS is one setting per zone, so the module manages a single resource.
# It stays disabled so the test zone doesn't order a certificate for every
# proxied hostname.

variable "cloudflare_account_id" {
  type = string
}

variable "cloudflare_zone_id" {
  type = string
}

variable "cloudflare_domain" {
  type = string
}

resource "cloudflare_total_tls" "cftftest" {
  zone_id = var.cloudflare_zone_id
  enabled = false
}
