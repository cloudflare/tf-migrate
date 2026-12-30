resource "cloudflare_record" "cftftest_tofu_only" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  name    = "tofu-only"
  value   = "tofu.example.com"
  type    = "CNAME"
  ttl     = 300
}
