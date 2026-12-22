# Terraform reads main.tf. OpenTofu reads main.tofu instead.
resource "cloudflare_dns_record" "cftftest_shared" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  name    = "shared"
  type    = "A"
  proxied = true
  ttl     = 1
  content = "192.0.2.1"
}

moved {
  from = cloudflare_record.cftftest_shared
  to   = cloudflare_dns_record.cftftest_shared
}
