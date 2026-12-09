variable "cloudflare_zone_id" {
  type    = string
  default = "0da42c8d2132a9ddaf714f9e7c920711"
}

variable "cftftest_cache_reserve_enabled" {
  type    = bool
  default = true
}

variable "cftftest_zone_ids" {
  type    = list(string)
  default = ["1da42c8d2132a9ddaf714f9e7c920712"]
}

resource "cloudflare_zone_cache_reserve" "cftftest_on" {
  zone_id = var.cloudflare_zone_id
  value   = "on"
}

resource "cloudflare_zone_cache_reserve" "cftftest_from_var" {
  for_each = toset(var.cftftest_zone_ids)
  zone_id  = each.value
  value    = (var.cftftest_cache_reserve_enabled) ? "on" : "off"
}
