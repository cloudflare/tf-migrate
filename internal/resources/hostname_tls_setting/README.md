# Hostname TLS Setting Migration Guide (v4 → v5)

This guide covers how `cloudflare_hostname_tls_setting` migrates from v4 to v5.

## Quick reference

| Aspect | v4 | v5 | Change |
|--------|----|----|--------|
| Resource name | `cloudflare_hostname_tls_setting` | `cloudflare_hostname_tls_setting` | No change |
| `zone_id`, `hostname` | Required | Required | No change |
| Setting name | `setting` | `setting_id` (`ciphers`, `min_tls_version`, or `http2`) | Renamed |
| `value` | String | Dynamic: a string for `min_tls_version` and `http2`, a list of strings for `ciphers` | Type changed, config unchanged |
| `created_at`, `updated_at` | Computed | Computed | No change |
| `status` | n/a | Computed | Added |
| `id` | Checksum of zone, hostname, and setting | The setting name | Changed |

tf-migrate renames `setting` to `setting_id` inside the resource and in references from other resources, locals, and outputs. A string `value` is valid for v5's dynamic attribute, so tf-migrate leaves it as written.

## State: re-import required

The v5 provider can't upgrade v4 state for this resource. Its state upgrader reads v4 state with the v5 schema, so the v4 string `value` doesn't decode as a dynamic value, and `setting_id` would come out empty because v4 stored it as `setting`. The first v5 plan fails until you replace the state entry.

tf-migrate prints a warning for each resource with its import ID. Before the first v5 plan, for each one:

1. Remove the v4 state entry with `terraform state rm 'cloudflare_hostname_tls_setting.<name>'`. The setting in Cloudflare doesn't change. Where `state rm` isn't available, comment out the resource block (Terraform rejects a `removed` block for a resource that's still declared), add this block, and apply with the v4 provider. Then delete the `removed` block and restore the resource.

   ```hcl
   removed {
     from = cloudflare_hostname_tls_setting.example
     lifecycle {
       destroy = false
     }
   }
   ```

2. Import it with the v5 provider. The import ID is `<zone_id>/<setting_id>/<hostname>`:

```hcl
import {
  to = cloudflare_hostname_tls_setting.example
  id = "0da42c8d2132a9ddaf714f9e7c920711/min_tls_version/app.example.com"
}
```

For a resource with `for_each`, write one `import` block with the same `for_each` and `to = cloudflare_hostname_tls_setting.<name>[each.key]`.

For a resource with `count`, write one `import` block per instance, each with its own ID: `to = cloudflare_hostname_tls_setting.<name>[0]`, then `[1]`, and so on.

## References to `id`

v4's `id` is a checksum of the zone, hostname, and setting. v5's `id` is the setting name, so two hostnames with the same setting have the same `id`. tf-migrate leaves `.id` references as written and warns about each one, so you can check that the expression still works.

## `cloudflare_hostname_tls_setting_ciphers`

v4 manages cipher suites with a separate resource, `cloudflare_hostname_tls_setting_ciphers`. v5 has no such resource. Ciphers are a `cloudflare_hostname_tls_setting` with `setting_id = "ciphers"` and a list `value`, and v4's `ports` has no v5 equivalent. tf-migrate doesn't migrate `cloudflare_hostname_tls_setting_ciphers` yet.

## Example

v4 configuration:

```hcl
resource "cloudflare_hostname_tls_setting" "example" {
  zone_id  = "0da42c8d2132a9ddaf714f9e7c920711"
  hostname = "app.example.com"
  setting  = "min_tls_version"
  value    = "1.2"
}
```

v5 configuration after migration:

```hcl
resource "cloudflare_hostname_tls_setting" "example" {
  zone_id    = "0da42c8d2132a9ddaf714f9e7c920711"
  hostname   = "app.example.com"
  setting_id = "min_tls_version"
  value      = "1.2"
}
```
