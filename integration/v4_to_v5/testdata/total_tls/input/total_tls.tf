variable "cloudflare_zone_id" {
  type    = string
  default = "0da42c8d2132a9ddaf714f9e7c920711"
}

variable "cftftest_total_tls_enabled" {
  type    = bool
  default = true
}

variable "cftftest_zone_ids" {
  type    = list(string)
  default = ["1da42c8d2132a9ddaf714f9e7c920712"]
}

resource "cloudflare_total_tls" "cftftest_with_ca" {
  zone_id               = var.cloudflare_zone_id
  enabled               = true
  certificate_authority = "lets_encrypt"
}

resource "cloudflare_total_tls" "cftftest_from_var" {
  for_each = toset(var.cftftest_zone_ids)
  zone_id  = each.value
  enabled  = var.cftftest_total_tls_enabled
}
