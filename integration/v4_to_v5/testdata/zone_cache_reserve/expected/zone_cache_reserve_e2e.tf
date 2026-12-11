# E2E test for cloudflare_zone_cache_reserve (v4 -> v5).
# Cache Reserve is one setting per zone, so the module manages a single
# resource. It stays disabled so the test zone doesn't start writing to
# Cache Reserve storage.

variable "cloudflare_account_id" {
  type = string
}

variable "cloudflare_zone_id" {
  type = string
}

variable "cloudflare_domain" {
  type = string
}

resource "cloudflare_zone_cache_reserve" "cftftest" {
  zone_id = var.cloudflare_zone_id
  value   = "off"
}
