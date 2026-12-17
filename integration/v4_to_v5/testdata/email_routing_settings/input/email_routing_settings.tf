# Email Routing settings is a zone-level singleton, so there is one resource.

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

resource "cloudflare_email_routing_settings" "cftftest_settings" {
  zone_id = var.cloudflare_zone_id
  enabled = true
}
