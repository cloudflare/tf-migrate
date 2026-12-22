# E2E fixture for cloudflare_hostname_tls_setting (v4 -> v5).
# Excluded from the supportability matrix: the v5 provider can't upgrade v4
# state for this resource, so it needs a state rm and import between the v4
# apply and the v5 plan. See internal/resources/hostname_tls_setting/README.md.

variable "cloudflare_account_id" {
  type = string
}

variable "cloudflare_zone_id" {
  type = string
}

variable "cloudflare_domain" {
  type = string
}

resource "cloudflare_hostname_tls_setting" "cftftest" {
  zone_id    = var.cloudflare_zone_id
  hostname   = "cftftest-tls.${var.cloudflare_domain}"
  value      = "1.2"
  setting_id = "min_tls_version"
}
