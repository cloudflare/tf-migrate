resource "cloudflare_dns_record" "cftftest_tofu_only" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  name    = "tofu-only"
  type    = "CNAME"
  ttl     = 300
  content = "tofu.example.com"
}

moved {
  from = cloudflare_record.cftftest_tofu_only
  to   = cloudflare_dns_record.cftftest_tofu_only
}
