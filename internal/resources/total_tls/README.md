# Total TLS Migration Guide (v4 → v5)

This guide covers how `cloudflare_total_tls` migrates from v4 to v5.

## Quick reference

| Aspect | v4 | v5 | Change |
|--------|----|----|--------|
| Resource name | `cloudflare_total_tls` | `cloudflare_total_tls` | No change |
| `zone_id` | Required, forces replacement | Required, forces replacement | No change |
| `enabled` | Required bool | Required bool | No change |
| `certificate_authority` | Optional, `google` or `lets_encrypt` | Optional, `google`, `lets_encrypt`, or `ssl_com` | New allowed value |
| `validity_period` | n/a | Computed | Added |

v5 accepts v4 configuration as written, so tf-migrate leaves it alone. Registering the resource stops tf-migrate from reporting configs that use it as unsupported.

## State

The v5 provider's state upgrader passes v4 state through unchanged, and the next refresh fills in `validity_period`. No manual state steps are needed. The API doesn't return `validity_period` while Total TLS is disabled, so the first v5 plan may show `validity_period = (known after apply)` as an in-place update that sends the same settings.

## Example

v4 and v5 configuration (identical):

```hcl
resource "cloudflare_total_tls" "example" {
  zone_id               = "0da42c8d2132a9ddaf714f9e7c920711"
  enabled               = true
  certificate_authority = "google"
}
```
