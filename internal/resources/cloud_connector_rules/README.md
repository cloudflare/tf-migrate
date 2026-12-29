# Cloud Connector Rules Migration Guide (v4 → v5)

This guide covers how `cloudflare_cloud_connector_rules` migrates from v4 to v5.

## Quick reference

| Aspect | v4 | v5 | Change |
|--------|----|----|--------|
| Resource name | `cloudflare_cloud_connector_rules` | `cloudflare_cloud_connector_rules` | No change |
| `zone_id` | Required | Required | No change |
| `rules` | Repeated `rules { ... }` blocks | List attribute of objects | Blocks converted, including `dynamic` blocks. Mixed static and `dynamic` blocks are merged with `concat()` in source order. A rule with a nested `dynamic "parameters"` block is left as written, with a warning |
| Rule `provider` | `provider` | `cloud_connector_rules_provider` | Renamed |
| Rule `parameters` | `parameters { host = ... }` block | `parameters = { host = ... }` object | Block converted |
| Rule `enabled`, `expression`, `description` | | | No change |

## State: blocked on the provider

No released v5 provider, up to and including v5.30.0, can upgrade v4 Cloud Connector rules state. v4 writes schema version 1, and the v5 resource only has an upgrader for version 0, so on v5.20.0 and later `terraform plan` fails with:

```text
This resource was implemented with an UpgradeState() method, however
Terraform was expecting an implementation for version 1 upgrade.
```

v5.19.0 and v5.19.1 instead reject the state as created by a newer provider version.

tf-migrate's config output is correct for v5. Hold the apply until the provider ships a state upgrader for this resource.

## References in other files

Each rule's `provider` field becomes `cloud_connector_rules_provider`. tf-migrate prints a "Review changed attribute reference" warning for each `.rules` reference, so you can update any that read `.provider`.

## Example

v4 configuration:

```hcl
resource "cloudflare_cloud_connector_rules" "example" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"

  rules {
    enabled     = true
    expression  = "http.request.uri.path wildcard \"/images/*\""
    provider    = "aws_s3"
    description = "images to S3"
    parameters {
      host = "images.s3.us-east-1.amazonaws.com"
    }
  }
}
```

v5 configuration after migration:

```hcl
resource "cloudflare_cloud_connector_rules" "example" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"

  rules = [
    {
      enabled                        = true
      expression                     = "http.request.uri.path wildcard \"/images/*\""
      description                    = "images to S3"
      cloud_connector_rules_provider = "aws_s3"
      parameters = {
        host = "images.s3.us-east-1.amazonaws.com"
      }
    }
  ]
}
```
