# OpenTofu reads main.tofu in place of main.tf.
resource "cloudflare_record" "cftftest_shared" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  name    = "shared"
  value   = "192.0.2.1"
  type    = "A"
  proxied = true
}
