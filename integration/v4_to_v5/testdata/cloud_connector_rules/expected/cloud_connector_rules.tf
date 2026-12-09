variable "cloudflare_zone_id" {
  type    = string
  default = "0da42c8d2132a9ddaf714f9e7c920711"
}

variable "cftftest_buckets" {
  type = list(object({ host = string, path = string }))
  default = [
    { host = "cftftest-a.s3.us-east-1.amazonaws.com", path = "/a/" },
  ]
}

resource "cloudflare_cloud_connector_rules" "cftftest_static" {
  zone_id = var.cloudflare_zone_id


  rules = [
    {
      enabled                        = true
      expression                     = "http.request.uri.path wildcard \"/images/*\""
      description                    = "cftftest images to S3"
      cloud_connector_rules_provider = "aws_s3"
      parameters = {
        host = "cftftest-images.s3.us-east-1.amazonaws.com"
      }
    },
    {
      enabled                        = false
      expression                     = "http.request.uri.path wildcard \"/assets/*\""
      cloud_connector_rules_provider = "cloudflare_r2"
      parameters = {
        host = "cftftest-assets.r2.dev"
      }
    }
  ]
}

resource "cloudflare_cloud_connector_rules" "cftftest_dynamic" {
  zone_id = var.cloudflare_zone_id

  rules = [for value in var.cftftest_buckets : {
    enabled                        = true
    expression                     = "starts_with(http.request.uri.path, \"${value.path}\")"
    cloud_connector_rules_provider = "aws_s3"
    parameters = {
      host = value.host
    }
  }]
}
