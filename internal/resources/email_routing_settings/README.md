# Email Routing Settings Migration Guide (v4 → v5)

This guide explains how `cloudflare_email_routing_settings` resources migrate from v4 to v5.

## Quick Reference

| Aspect | v4 | v5 | Change |
|--------|----|----|--------|
| Resource name | `cloudflare_email_routing_settings` | `cloudflare_email_routing_settings` | No change |
| `zone_id` | Required | Required | No change |
| `enabled` | Required | Read-only | Removed from config |
| `skip_wizard` | Optional | Read-only | Removed from config |
| `support_subaddress` | Not available | Optional | New, not set by the migration |

---

## Migration Example

**v4 Configuration:**
```hcl
resource "cloudflare_email_routing_settings" "example" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  enabled = true
}
```

**v5 Configuration (After Migration):**
```hcl
resource "cloudflare_email_routing_settings" "example" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
}
```

---

## Manual Steps

The resource enables Email Routing when Terraform creates it and disables Email
Routing when Terraform destroys it. This is the same in v4 and v5. v5 has no
argument to keep Email Routing disabled.

If `enabled` is not the literal `true` (for example `enabled = false` or
`enabled = var.email_routing`), the migration removes the attribute and shows
the warning `Action required: cloudflare_email_routing_settings.<name> enables
Email Routing`. If Email Routing must stay disabled, remove the resource from
the configuration.
