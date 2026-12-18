variable "cloudflare_zone_id" {
  type    = string
  default = "0da42c8d2132a9ddaf714f9e7c920711"
}

variable "cftftest_hostnames" {
  type    = list(string)
  default = ["cftftest-a.example.com", "cftftest-b.example.com"]
}

resource "cloudflare_hostname_tls_setting" "cftftest_min_tls" {
  zone_id    = var.cloudflare_zone_id
  hostname   = "cftftest.example.com"
  value      = "1.2"
  setting_id = "min_tls_version"
}

resource "cloudflare_hostname_tls_setting" "cftftest_http2" {
  for_each   = toset(var.cftftest_hostnames)
  zone_id    = var.cloudflare_zone_id
  hostname   = each.value
  value      = "on"
  setting_id = "http2"
}

output "cftftest_min_tls_setting" {
  value = cloudflare_hostname_tls_setting.cftftest_min_tls.setting_id
}
