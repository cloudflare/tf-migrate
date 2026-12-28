# Zero Trust DNS Location Migration Guide (v4 → v5)

This guide covers how `cloudflare_teams_location` and `cloudflare_zero_trust_dns_location` migrate from v4 to v5.

## Quick reference

| Aspect | v4 | v5 | Change |
|--------|----|----|--------|
| Resource name | `cloudflare_teams_location` | `cloudflare_zero_trust_dns_location` | Renamed, `moved {}` block generated |
| Alt resource name | `cloudflare_zero_trust_dns_location` | `cloudflare_zero_trust_dns_location` | No change |
| `networks` | `networks { network = ... }` blocks, or a list attribute | List attribute of `{ network = ... }` | Blocks converted, including `dynamic` blocks |
| `endpoints` | Block with `ipv4`, `ipv6`, `doh`, `dot` blocks | Object attribute with `ipv4`, `ipv6`, `doh`, `dot` objects | Blocks converted |
| Endpoint `networks` | Blocks inside `ipv6`, `doh`, `dot` | List attribute | Blocks converted |
| Endpoint `authentication_enabled` | Computed | Removed | Removed from config if present. `require_token` on `doh` and `dot` is kept |
| `dns_destination_ipv6_block_id` | Optional and computed | Computed only | Removed from config |
| `anonymized_logs_enabled`, `ip`, `doh_subdomain`, `ipv4_destination`, `ipv4_destination_backup` | Computed | Removed or computed only | Removed from config if present |
| `account_id`, `name`, `client_default`, `ecs_support`, `dns_destination_ips_id` | | | No change |

v5 requires all four of `ipv4`, `ipv6`, `doh`, and `dot` once `endpoints` is set. The v4 provider needed all four too, so applied v4 configurations already have them. If one is missing, tf-migrate warns and you add it by hand.

## Dynamic blocks

`dynamic "networks"` blocks become `for` expressions, at the top level and inside endpoints. When there are several, or a mix of static and dynamic blocks, tf-migrate joins them with `concat()`.

tf-migrate can't convert `dynamic "endpoints"`, or a dynamic `ipv4`, `ipv6`, `doh`, or `dot` block inside `endpoints`. It leaves `endpoints` as written and warns, and you rewrite it as an object by hand. Carry over `require_token` when you do, since leaving it out can weaken authentication.

## State: blocked on the provider

No released v5 provider, up to and including v5.30.0, can upgrade v4 DNS location state. The v5 upgrader decodes v4 state against the v5 schema, so `terraform plan` fails with:

```text
AttributeName("endpoints"): invalid JSON, expected "{", got "["
```

The v5 resource also has no `MoveState`, so the `moved {}` block from `cloudflare_teams_location` fails with "The target resource implementation does not include move resource state support."

tf-migrate's config output is correct for v5. Hold the apply until the provider ships a state upgrader for this resource. If you're migrating from `cloudflare_teams_location`, also wait for the provider to support moving state from that name.

## References in other files

- `.anonymized_logs_enabled` no longer exists in v5. tf-migrate warns about each reference.
- `endpoints` and its entries become single objects, so `.endpoints[0].doh[0].enabled` becomes `.endpoints.doh.enabled`. tf-migrate warns about each reference instead of rewriting it.

## Example

v4 configuration:

```hcl
resource "cloudflare_teams_location" "office" {
  account_id = "f037e56e89293a057740de681ac9abbe"
  name       = "office"

  networks {
    network = "192.0.2.0/24"
  }

  endpoints {
    ipv4 {
      enabled = true
    }
    ipv6 {
      enabled = false
    }
    doh {
      enabled = true
    }
    dot {
      enabled = false
    }
  }
}
```

v5 configuration after migration:

```hcl
resource "cloudflare_zero_trust_dns_location" "office" {
  account_id = "f037e56e89293a057740de681ac9abbe"
  name       = "office"

  networks = [
    {
      network = "192.0.2.0/24"
    }
  ]
  endpoints = {
    ipv4 = {
      enabled = true
    }
    ipv6 = {
      enabled = false
    }
    doh = {
      enabled = true
    }
    dot = {
      enabled = false
    }
  }
}

moved {
  from = cloudflare_teams_location.office
  to   = cloudflare_zero_trust_dns_location.office
}
```
