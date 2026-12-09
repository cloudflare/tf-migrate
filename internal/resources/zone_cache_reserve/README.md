# Zone Cache Reserve Migration Guide (v4 → v5)

This guide covers how `cloudflare_zone_cache_reserve` migrates from v4 to v5.

## Quick reference

| Aspect | v4 | v5 | Change |
|--------|----|----|--------|
| Resource name | `cloudflare_zone_cache_reserve` | `cloudflare_zone_cache_reserve` | No change |
| `zone_id` | Required | Required | No change |
| Setting | `enabled` (bool, required) | `value` (`"on"` or `"off"`, defaults to `"off"`) | Replaced |
| `editable`, `modified_on` | n/a | Computed | Added |

| v4 `enabled` | v5 `value` |
|---|---|
| `true` | `"on"` |
| `false` | `"off"` |
| any expression | `(<expression>) ? "on" : "off"` |

## State

The v5 provider's state upgrader drops the v4 `enabled` key, and the next refresh reads `value` from the API. No manual state steps are needed.

## References in other files

References to `cloudflare_zone_cache_reserve.<name>.enabled` elsewhere in your configuration expect a bool, so tf-migrate doesn't rename them to `.value`. It prints a warning for each one instead. Replace them with `(cloudflare_zone_cache_reserve.<name>.value == "on")`.

## Example

v4 configuration:

```hcl
resource "cloudflare_zone_cache_reserve" "example" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  enabled = true
}
```

v5 configuration after migration:

```hcl
resource "cloudflare_zone_cache_reserve" "example" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  value   = "on"
}
```
