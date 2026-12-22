# Workers Cron Trigger Migration Guide (v4 → v5)

This guide covers how `cloudflare_worker_cron_trigger` and `cloudflare_workers_cron_trigger` migrate from v4 to v5.

## Quick reference

| Aspect | v4 | v5 | Change |
|--------|----|----|--------|
| Resource name | `cloudflare_worker_cron_trigger` | `cloudflare_workers_cron_trigger` | Renamed, `moved {}` block generated |
| Alt resource name | `cloudflare_workers_cron_trigger` | `cloudflare_workers_cron_trigger` | No change |
| `account_id`, `script_name` | Required | Required | No change |
| `schedules` | Set of cron strings | List of `{ cron = "..." }` objects | Restructured |

| v4 `schedules` | v5 `schedules` |
|---|---|
| `["*/5 * * * *", "0 0 * * MON"]` | `[{ cron = "*/5 * * * *" }, { cron = "0 0 * * MON" }]` |
| any other expression, like `var.crons` | `[for schedule in var.crons : { cron = schedule }]` |

## State: blocked on the provider

No released v5 provider, up to and including v5.30.0, can upgrade v4 cron trigger state. The v5 upgrader decodes v4 state against the v5 schema, so `terraform plan` fails with:

```text
AttributeName("schedules").ElementKeyInt(0): invalid JSON, expected "{", got "*/5 * * * *"
```

The v5 resource also has no `MoveState`, so the `moved {}` block from `cloudflare_worker_cron_trigger` fails with "The target resource implementation does not include move resource state support."

tf-migrate's config output is correct for v5. Hold the apply until the provider ships a state upgrader for this resource.

## References in other files

v5 `schedules` entries are objects, so expressions that read `.schedules` as strings need `.cron`. tf-migrate prints a "Review changed attribute reference" warning for each one. For example, `cloudflare_workers_cron_trigger.example.schedules` becomes `[for s in cloudflare_workers_cron_trigger.example.schedules : s.cron]`.

## Example

v4 configuration:

```hcl
resource "cloudflare_worker_cron_trigger" "example" {
  account_id  = "f037e56e89293a057740de681ac9abbe"
  script_name = "my-worker"
  schedules   = ["*/5 * * * *", "0 0 * * MON"]
}
```

v5 configuration after migration:

```hcl
resource "cloudflare_workers_cron_trigger" "example" {
  account_id  = "f037e56e89293a057740de681ac9abbe"
  script_name = "my-worker"
  schedules = [
    { cron = "*/5 * * * *" },
    { cron = "0 0 * * MON" }
  ]
}

moved {
  from = cloudflare_worker_cron_trigger.example
  to   = cloudflare_workers_cron_trigger.example
}
```
