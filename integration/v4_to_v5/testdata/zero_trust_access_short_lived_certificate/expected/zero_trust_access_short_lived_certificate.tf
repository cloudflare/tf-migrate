variable "cloudflare_account_id" {
  type    = string
  default = "f037e56e89293a057740de681ac9abbe"
}

variable "cloudflare_zone_id" {
  type    = string
  default = "0da42c8d2132a9ddaf714f9e7c920711"
}

variable "app_ids" {
  type    = list(string)
  default = ["6cd6cea3-3ef2-4542-9aea-85a0bbcd5414"]
}

output "cftftest_legacy_app" {
  value = cloudflare_zero_trust_access_short_lived_certificate.cftftest_legacy.app_id
}

output "cftftest_zone_key" {
  value = cloudflare_zero_trust_access_short_lived_certificate.cftftest_zone.public_key
}

# Deprecated v4 name: renamed in v5 with a moved block
resource "cloudflare_zero_trust_access_short_lived_certificate" "cftftest_legacy" {
  account_id = var.cloudflare_account_id
  app_id     = "6cd6cea3-3ef2-4542-9aea-85a0bbcd5414"
}

moved {
  from = cloudflare_access_ca_certificate.cftftest_legacy
  to   = cloudflare_zero_trust_access_short_lived_certificate.cftftest_legacy
}

# Current v4 name, zone scoped
resource "cloudflare_zero_trust_access_short_lived_certificate" "cftftest_zone" {
  zone_id = var.cloudflare_zone_id
  app_id  = "7cd6cea3-3ef2-4542-9aea-85a0bbcd5415"
}

resource "cloudflare_zero_trust_access_short_lived_certificate" "cftftest_each" {
  for_each   = toset(var.app_ids)
  account_id = var.cloudflare_account_id
  app_id     = each.value
}
