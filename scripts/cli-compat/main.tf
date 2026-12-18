# Minimal v4 config for scripts/cli-compat.sh. Kept tiny on purpose: the check
# is about the CLI (lock file format, registry address, init/validate), not
# about any one resource's migration, which the unit and e2e tests cover.
terraform {
  required_providers {
    cloudflare = {
      source  = "cloudflare/cloudflare"
      version = "4.52.7"
    }
  }
}

resource "cloudflare_record" "example" {
  zone_id = "0123456789abcdef0123456789abcdef"
  name    = "example.com"
  type    = "A"
  value   = "192.0.2.1"
}
