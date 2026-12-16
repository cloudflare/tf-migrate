# Email Routing Rule Migration Guide (v4 → v5)

This guide explains how `cloudflare_email_routing_rule` resources migrate from v4 to v5.

The same migration applies to `cloudflare_email_routing_catch_all`. It has the
same `matcher` and `action` blocks, but no `priority`, and its matcher has only
`type`.

## Quick Reference

| Aspect | v4 | v5 | Change |
|--------|----|----|--------|
| Resource name | `cloudflare_email_routing_rule` | `cloudflare_email_routing_rule` | No change |
| `zone_id`, `enabled` | Attributes | Attributes | No change |
| `name` | Required | Optional | No config change |
| `priority` | Integer | Number | No config change |
| `matcher` | Repeated blocks | `matchers` list attribute | Structure change, renamed |
| `action` | Repeated blocks | `actions` list attribute | Structure change, renamed |
| `action.value` | Set of strings | List of strings | No config change |
| `owner_worker_tag`, `source` | Not available | Optional | New, not set by the migration |

---

## Migration Examples

### Example 1: Forward Rule

**v4 Configuration:**
```hcl
resource "cloudflare_email_routing_rule" "example" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  name    = "terraform rule"
  enabled = true

  matcher {
    type  = "literal"
    field = "to"
    value = "test@example.com"
  }

  action {
    type  = "forward"
    value = ["destination@example.net"]
  }
}
```

**v5 Configuration (After Migration):**
```hcl
resource "cloudflare_email_routing_rule" "example" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  name    = "terraform rule"
  enabled = true

  matchers = [
    {
      type  = "literal"
      field = "to"
      value = "test@example.com"
    }
  ]
  actions = [
    {
      type  = "forward"
      value = ["destination@example.net"]
    }
  ]
}
```

### Example 2: Dynamic Block

**v4 Configuration:**
```hcl
resource "cloudflare_email_routing_rule" "example" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  name    = "terraform rule"

  matcher {
    type = "all"
  }

  dynamic "action" {
    for_each = var.destinations
    content {
      type  = "forward"
      value = [action.value]
    }
  }
}
```

**v5 Configuration (After Migration):**
```hcl
resource "cloudflare_email_routing_rule" "example" {
  zone_id = "0da42c8d2132a9ddaf714f9e7c920711"
  name    = "terraform rule"

  matchers = [
    {
      type = "all"
    }
  ]
  actions = [for k, v in var.destinations : {
    type  = "forward"
    value = [v]
  }]
}
```

---

## Manual Steps

The migration converts one dynamic block for each of `matcher` and `action`. It
leaves a dynamic block in place and shows the warning `Dynamic block not
migrated on <resource type>.<name>` in these cases:

- The dynamic block has no `for_each` or no `content` block.
- The `content` block contains nested blocks.
- The rule has other static or dynamic blocks of the same type.

Rewrite the remaining blocks by hand as a `matchers` or `actions` list.
