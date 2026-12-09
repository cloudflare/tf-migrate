# Zero Trust Access Short-Lived Certificate Migration Guide (v4 → v5)

This guide covers how `cloudflare_access_ca_certificate` and `cloudflare_zero_trust_access_short_lived_certificate` resources migrate from v4 to v5.

## Quick reference

| Aspect | v4 | v5 | Change |
|--------|----|----|--------|
| Resource name | `cloudflare_access_ca_certificate` | `cloudflare_zero_trust_access_short_lived_certificate` | Renamed, `moved {}` block generated |
| Alt resource name | `cloudflare_zero_trust_access_short_lived_certificate` | `cloudflare_zero_trust_access_short_lived_certificate` | No change |
| Application reference | `application_id` | `app_id` | Renamed |
| `account_id`, `zone_id` | Optional | Optional | No change |
| `aud`, `public_key` | Computed | Computed | No change |

tf-migrate rewrites `.application_id` references in other files, such as outputs, to `.app_id`.

## State

From v5.22.0, the provider migrates state on its own. Its `UpgradeState` renames `application_id` to `app_id`, and its `MoveState` accepts the `moved {}` block from `cloudflare_access_ca_certificate`. No manual state steps are needed.

Use v5.22.0 or later: v5.19.0 through v5.21.1 can't upgrade the state. On those versions the same-name path plans a replacement, which issues a new certificate authority (CA) public key and breaks SSH for every host that trusts the old one, and the `moved {}` path fails. tf-migrate prints a warning for every certificate it migrates, because it can't tell which provider version you'll apply with.

## Example

v4 configuration:

```hcl
resource "cloudflare_access_ca_certificate" "example" {
  account_id     = "f037e56e89293a057740de681ac9abbe"
  application_id = cloudflare_zero_trust_access_application.example.id
}
```

v5 configuration after migration:

```hcl
resource "cloudflare_zero_trust_access_short_lived_certificate" "example" {
  account_id = "f037e56e89293a057740de681ac9abbe"
  app_id     = cloudflare_zero_trust_access_application.example.id
}

moved {
  from = cloudflare_access_ca_certificate.example
  to   = cloudflare_zero_trust_access_short_lived_certificate.example
}
```

Resources that already use `cloudflare_zero_trust_access_short_lived_certificate` get the same `app_id` rename without a `moved {}` block.
