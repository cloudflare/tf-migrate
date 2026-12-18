# E2E test for cloudflare_cloud_connector_rules (v4 -> v5).
# The resource holds every Cloud Connector rule on the zone, so the module
# manages one resource. Rules point at documentation hostnames and are
# disabled, so no traffic is routed.

variable "cloudflare_account_id" {
  type = string
}

variable "cloudflare_zone_id" {
  type = string
}

variable "cloudflare_domain" {
  type = string
}

resource "cloudflare_cloud_connector_rules" "cftftest" {
  zone_id = var.cloudflare_zone_id


  rules = [
    {
      enabled                        = false
      expression                     = "http.request.uri.path wildcard \"/cftftest-images/*\""
      description                    = "cftftest images"
      cloud_connector_rules_provider = "aws_s3"
      parameters = {
        host = "cftftest-images.s3.us-east-1.amazonaws.com"
      }
    },
    {
      enabled                        = false
      expression                     = "http.request.uri.path wildcard \"/cftftest-assets/*\""
      cloud_connector_rules_provider = "cloudflare_r2"
      parameters = {
        host = "cftftest-assets.example.com"
      }
    }
  ]
}
