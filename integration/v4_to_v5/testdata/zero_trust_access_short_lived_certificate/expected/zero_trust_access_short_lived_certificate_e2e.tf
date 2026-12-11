# E2E test for cloudflare_zero_trust_access_short_lived_certificate (v4 -> v5).
# Each certificate needs its own Access application, so the module creates two
# self-hosted apps on the test domain and issues one certificate per app, one
# under each v4 resource name.

variable "cloudflare_account_id" {
  type = string
}

variable "cloudflare_zone_id" {
  type = string
}

variable "cloudflare_domain" {
  type = string
}

resource "cloudflare_zero_trust_access_application" "cftftest_slc_legacy" {
  account_id                 = var.cloudflare_account_id
  name                       = "cftftest-slc-legacy"
  domain                     = "cftftest-slc-legacy.${var.cloudflare_domain}"
  type                       = "self_hosted"
  http_only_cookie_attribute = false
}

resource "cloudflare_zero_trust_access_application" "cftftest_slc_current" {
  account_id                 = var.cloudflare_account_id
  name                       = "cftftest-slc-current"
  domain                     = "cftftest-slc-current.${var.cloudflare_domain}"
  type                       = "self_hosted"
  http_only_cookie_attribute = false
}

resource "cloudflare_zero_trust_access_short_lived_certificate" "cftftest_legacy" {
  account_id = var.cloudflare_account_id
  app_id     = cloudflare_zero_trust_access_application.cftftest_slc_legacy.id
}

moved {
  from = cloudflare_access_ca_certificate.cftftest_legacy
  to   = cloudflare_zero_trust_access_short_lived_certificate.cftftest_legacy
}

resource "cloudflare_zero_trust_access_short_lived_certificate" "cftftest_current" {
  account_id = var.cloudflare_account_id
  app_id     = cloudflare_zero_trust_access_application.cftftest_slc_current.id
}
