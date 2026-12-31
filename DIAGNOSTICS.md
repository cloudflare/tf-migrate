# Migration diagnostics

## Manual action required: permission_groups contains unrecognized expressions

**Severity:** Warning

**Resource:** `cloudflare_api_token`

tf-migrate preserves expressions it cannot recognize as literal permission IDs
or supported permission-group datasource lookups. List elements are wrapped as
`{ id = <expression> }`, and collection expressions are mapped to ID objects.
Unsupported object comprehensions are preserved unchanged. Review the named
file and ensure every `id` evaluates to a permission group ID.

## Unknown attribute reference: data.cloudflare_api_token_permission_groups_list

**Severity:** Warning

**Data source:** `cloudflare_api_token_permission_groups`

The renamed v5 datasource exposes `result`, not the v4 `permissions`, `zone`,
`account`, `user`, or `r2` maps. Remaining references in locals, outputs, or other
expressions require manual updates. Each warning names the reference and file.
Indexed instances (`all[0]`, `all["key"]`, or `all[each.key]`) are included in
this scan. Supported indexed lookups inside token policies are migrated
automatically; the warning applies to references left elsewhere.
Look up IDs by name in `result`, adding the original map's scope filter. The
v4 `id` checksum has no direct replacement either.

Use `one([...])` to reject ambiguous matches; it returns `null` when no entry
matches. Deprecated `.permissions[...]` lookups lack a scope, so overlapping
names may require choosing a scope explicitly.

See the [API token migration guide](internal/resources/api_token/README.md#permission-group-data-source-references)
for the scope table, examples, and supported expression forms.

## Review changed attribute reference: cloudflare_address_map

The referenced attribute still exists in v5, but the type of its entries has
changed. Update expressions that project `.ip` from `ips` to consume the
strings directly. Review any membership consumer that uses `can_delete`;
v5 membership objects contain only `identifier` and `kind`. Consumers that
only count entries or use the unchanged membership fields can stay as they are.

## Action required: use provider v5.22.0 or later

**Severity:** Warning

**Resource:** `cloudflare_zero_trust_access_short_lived_certificate`

Cloudflare provider versions before v5.22.0 can't upgrade this resource's v4
state. The plan then treats the `app_id` rename as a change that forces
replacement, which issues a new CA public key and breaks SSH for every host
that trusts the old one. Target v5.22.0 or later, and check that the plan
shows no replacement for this resource before you apply.

## Unknown attribute reference: cloudflare_zone_cache_reserve

**Severity:** Warning

**Resource:** `cloudflare_zone_cache_reserve`

v5 replaces the `enabled` bool with `value`, a string set to `"on"` or `"off"`.
tf-migrate converts `enabled` inside the resource, but references to `.enabled`
in other expressions still expect a bool. Replace each one with
`(<resource>.value == "on")`. Each warning names the reference and file.

## Action required: rewrite dynamic rules on cloudflare_cloud_connector_rules

**Severity:** Warning

**Resource:** `cloudflare_cloud_connector_rules`

tf-migrate left the `rules` blocks in place because it can't convert one of
them: a rule has a nested `dynamic "parameters"` block, or a `dynamic "rules"`
block has no `for_each` or `content`. v5 expects `rules` to be a list
attribute, so the configuration won't validate until you rewrite the blocks.
The warning has an example.

## Review changed attribute reference: cloudflare_cloud_connector_rules

**Severity:** Warning

**Resource:** `cloudflare_cloud_connector_rules`

v5 renames each rule's `provider` field to `cloud_connector_rules_provider`.
Update expressions that read `.provider` from `rules` entries. Consumers that
read other rule fields, or only count the rules, can stay as they are.

## Action required: re-import cloudflare_hostname_tls_setting with the v5 provider

**Severity:** Warning

**Resource:** `cloudflare_hostname_tls_setting`

The v5 provider can't upgrade v4 state for this resource. The v4 string
`value` doesn't decode as v5's dynamic `value`, and v4 stored the setting name
as `setting`, not `setting_id`. tf-migrate migrates the config, but the first
v5 plan fails until you replace the state entry. For each resource, remove the
v4 state entry with `terraform state rm`, then import it with the v5 provider.
Where `state rm` isn't available, comment out the resource block, apply a
`removed {}` block with `lifecycle { destroy = false }` using the v4 provider,
then restore the resource and add the `import {}` block. The warning gives the import ID,
`<zone_id>/<setting_id>/<hostname>`, with literal values filled in. The setting
in Cloudflare doesn't change.

## Review changed attribute reference: cloudflare_hostname_tls_setting

**Severity:** Warning

**Resource:** `cloudflare_hostname_tls_setting`

`id` still exists in v5, but it's the setting name (for example
`min_tls_version`) instead of v4's checksum of the zone, hostname, and setting.
It's no longer unique across hostnames. Check any expression that reads `.id`,
especially one that uses it as a map key.

## Action required: add missing endpoints

**Severity:** Warning

**Resource:** `cloudflare_zero_trust_dns_location`

v5 requires `ipv4`, `ipv6`, `doh`, and `dot` inside `endpoints`. The warning
names the ones the v4 configuration left out. Add each with the setting the
location has today, for example `ipv6 = { enabled = false }`. The v4 provider
failed on a partial `endpoints` block, so this mostly affects configurations
that were never applied.

## Action required: rewrite dynamic blocks on cloudflare_zero_trust_dns_location

**Severity:** Warning

**Resource:** `cloudflare_zero_trust_dns_location`

tf-migrate left a block in place because it can't convert it: a dynamic
`endpoints` block, a dynamic `ipv4`, `ipv6`, `doh`, or `dot` block inside
`endpoints`, or a dynamic `networks` block without `for_each` or `content`. v5
expects attributes, so the configuration won't validate until you rewrite it.
Carry over `require_token` when you do, since leaving it out can weaken
authentication.

## Unknown attribute reference: cloudflare_zero_trust_dns_location

**Severity:** Warning

**Resource:** `cloudflare_zero_trust_dns_location`

v5 removed `anonymized_logs_enabled`, so references to it need to go. v5 also
makes `endpoints` and its `ipv4`, `ipv6`, `doh`, and `dot` entries single
objects. References like `.endpoints[0].doh[0].enabled` become
`.endpoints.doh.enabled`.

## Unknown attribute reference: cloudflare_zero_trust_tunnel_cloudflared cname

**Severity:** Warning

**Resource:** `cloudflare_tunnel`, `cloudflare_zero_trust_tunnel_cloudflared`

v5 has no `cname` attribute. tf-migrate rewrites references to
`"${<tunnel>.id}.cfargotunnel.com"`, which is the value v4 returned. It can't do
that for a splat, such as `<tunnel>[*].cname`, because the result is a list.
Rewrite the splat by hand:

```hcl
[for t in cloudflare_zero_trust_tunnel_cloudflared.<name> : "${t.id}.cfargotunnel.com"]
```

## Review changed attribute reference: cloudflare_workers_cron_trigger

**Severity:** Warning

**Resource:** `cloudflare_workers_cron_trigger`

v5 `schedules` entries are `{ cron }` objects instead of strings. Expressions
that read `.schedules` as a list of cron strings need `.cron`, for example
`[for s in <resource>.schedules : s.cron]`. Consumers that only count the
entries can stay as they are.

## Action required: review Gateway policy precedence

**Severity:** Warning

**Resources:** `cloudflare_teams_rule`, `cloudflare_zero_trust_gateway_policy`

The v4 provider applied a hash calculation to Gateway precedence. Live API
values can differ from configuration, and policies with duplicate configured
values can have a distinct live order. tf-migrate preserves configured values
and expressions; it does not infer or automatically renumber policy order.

Before applying with v5, inspect the live order of all relevant policies and
assign unique precedence values that preserve it. Lower values run first within
each processing phase. Review allow exceptions and catch-all block policies
together. Do not substitute API values for only some policies while retaining
configured values for others. A planned precedence update can reorder policies
on apply; it is not merely a state-format change.

See the [Gateway migration guide](internal/resources/zero_trust_gateway_policy/README.md#action-required-review-gateway-policy-precedence)
for details.

## Warning: dynamic block not migrated on cloudflare_ruleset

**Severity:** Warning

**Resources:** `cloudflare_ruleset`

**Summary:** `Dynamic <type> block not migrated on cloudflare_ruleset.<name>`

v5 turns every nested block in a ruleset into an attribute, and a block cannot
appear inside an object value, so tf-migrate rewrites `dynamic` blocks as `for`
expressions. It leaves the block as written and emits this warning when the
block has no `for_each` or no `content`, sets `labels`, or sits where
tf-migrate does not convert dynamic blocks (for example `dynamic "headers"`
outside `action_parameters`). The other blocks of the same type are then left
as written too, since converting them would drop this one from the list.

Rewrite the block by hand as a `for` expression. Use a list for `rules`,
`categories`, `status_code_ttl` and `algorithms`, and `one([for ...])` for any
other block type. See the [ruleset migration guide](internal/resources/ruleset/README.md#example-6-dynamic-blocks-inside-a-rule).

## Action required: policies not converted on cloudflare_zero_trust_access_application

**Severity:** Warning

**Resources:** `cloudflare_access_application`, `cloudflare_zero_trust_access_application`

v5 expects `policies` to be a list of objects with `id` and `precedence`.
tf-migrate converts a plain list literal, such as `[a.id, b.id]`, element by
element and uses each element's position as its precedence. Any other value,
such as a variable, `concat(...)`, or a `for` expression, is left unchanged.
`terraform validate` does not reject the unchanged value, so convert it by hand
before you plan:

```hcl
policies = [for i, id in <expression> : { id = id, precedence = i + 1 }]
```

## Action required: check account_id in state for cloudflare_zero_trust_access_application

**Severity:** Warning

**Resource:** `cloudflare_access_application`, `cloudflare_zero_trust_access_application`

The application's configuration sets `zone_id` but not `account_id`. v4 import
IDs have the form `<account_id>/<app_id>`, and v4 computes `account_id`, so an
imported application can have `account_id` in state while its configuration
names only a zone. v4 then managed it at the account level. The v5 state
upgrade keeps `account_id`, and a configuration without it plans `account_id`
to `null`, which replaces the application. The new application gets a new AUD,
and every service that validates the old AUD loses access.

tf-migrate doesn't read state, so it warns for every zone-scoped application.
Before you upgrade, check the state with the v4 provider. Use the resource type
from your v4 configuration, `cloudflare_access_application` or
`cloudflare_zero_trust_access_application`; the warning shows the exact command:

```sh
terraform state show cloudflare_access_application.example
```

If the output has `account_id`, add it next to `zone_id`:

```hcl
resource "cloudflare_zero_trust_access_application" "example" {
  account_id = "<account_id from state>"
  zone_id    = "<zone_id>"
  # ...
}
```

The plan then updates the application in place. If the state has no
`account_id`, no change is needed.

## Action required: check duration on cloudflare_zero_trust_access_service_token

**Severity:** Warning

**Resources:** `cloudflare_access_service_token`, `cloudflare_zero_trust_access_service_token`

The configuration doesn't set `duration`. v4 kept the duration the token
already had, but v5 defaults it to `8760h` (one year). The first v5 apply
resets any other duration, so a token that never expired stops working after a
year.

Look up the current value in state, with the resource type from your v4
configuration:

```bash
terraform state show cloudflare_access_service_token.example
```

If it isn't `8760h`, set it before you apply:

```hcl
resource "cloudflare_zero_trust_access_service_token" "example" {
  account_id = "f037e56e89293a057740de681ac9abbe"
  name       = "example"
  duration   = "forever"
}
```

There is no warning when `lifecycle.ignore_changes` covers `duration`, because
Terraform then keeps the value from state.

## Access policy condition needs manual migration

**Severity:** Warning

**Resources:** `cloudflare_access_policy`, `cloudflare_zero_trust_access_policy`

When tf-migrate can't convert an `include`, `exclude`, or `require` expression
to v5 syntax, it leaves the v4 value in place and writes a
`# MIGRATION WARNING` comment naming the attribute. Writing `null` instead
would silently change what the policy matches, while the v4 value fails
`terraform validate`, so you can't apply it by accident. Rewrite the named
attribute in v5 syntax before you plan.

## Action required: could not resolve type on cloudflare_authenticated_origin_pulls_certificate

**Severity:** Warning

**Resource:** `cloudflare_authenticated_origin_pulls_certificate`

v5 splits this resource by `type`: per-zone certificates keep the
`cloudflare_authenticated_origin_pulls_certificate` type, and per-hostname
certificates become `cloudflare_authenticated_origin_pulls_hostname_certificate`.
When `type` is not a string literal, for example `type = var.cert_type`,
tf-migrate cannot tell which one applies, so it migrates the certificate as
per-zone. If it is per-hostname, rename the resource, add the `moved` block from
the warning, and update every reference to the new type.

## Action required: cloudflare_email_routing_settings enables Email Routing

**Severity:** Warning

**Resource:** `cloudflare_email_routing_settings`

The v4 configuration set `enabled` to a value other than the literal `true`,
for example `enabled = false` or `enabled = var.email_routing`. In v5, `enabled`
is read-only, so tf-migrate removes it. Creating the resource enables Email
Routing for the zone, and destroying it disables Email Routing. If Email
Routing must stay disabled, remove the resource from the configuration.

## Dynamic block not migrated on cloudflare_email_routing_rule

**Severity:** Warning

**Resource:** `cloudflare_email_routing_rule`, `cloudflare_email_routing_catch_all`

v5 replaces the `matcher` and `action` blocks with the `matchers` and `actions`
list attributes. tf-migrate converts one dynamic block of each type to a `for`
expression. It leaves a dynamic block in place when the block has no `for_each`
or `content`, when its `content` has nested blocks, when the rule also has
static blocks of the same type (those stay too), or when the rule has more than
one dynamic block of the same type (the first is converted). The warning names
the reason. The configuration does not validate until you rewrite the blocks by
hand:

```hcl
matchers = [for k, v in <for_each> : {
  type  = v.type
  field = v.field
  value = v.value
}]
```

## Action required: replace the moved block for cloudflare_workers_custom_domain

**Severity:** Warning

**Resource:** `cloudflare_workers_domain`

v4 accepted `cloudflare_workers_domain` as a second name for
`cloudflare_worker_domain`. tf-migrate renames both to
`cloudflare_workers_custom_domain` and writes a `moved` block, but Cloudflare
provider versions up to and including v5.30.0 can only move state from
`cloudflare_worker_domain`. `terraform plan` fails on the `moved` block from the
plural name. Replace that `moved` block with a `removed` block and an `import`
block:

```hcl
removed {
  from = cloudflare_workers_domain.example
  lifecycle {
    destroy = false
  }
}

import {
  to = cloudflare_workers_custom_domain.example
  id = "<account_id>/<domain_id>"
}
```

The domain ID is the `id` attribute of the v4 resource. Run
`terraform state show cloudflare_workers_domain.example` with the v4 provider to
read it.

## Lookup must match exactly one application

**Severity:** Info (shown with `--verbose`)

**Data source:** `cloudflare_access_application`, `cloudflare_zero_trust_access_application`

tf-migrate moves the v4 `name` or `domain` lookup into the v5 `filter`, with
`exact = true`. v4 used the first Access application that matched. v5 fails at
plan time unless exactly one application matches. Application names don't have
to be unique, so if several applications share the name or domain, look the
application up with `app_id` instead.

## Migrated a shared file outside the config directory

**Severity:** Warning

A `.tf` file in the configuration is a symlink to a file outside the config
directory, and the migration ran in place. tf-migrate migrates each real file
once, through whichever path reaches it, so the shared file itself now holds
the v5 configuration. Every other configuration that links to it sees the
change. Before you commit, check that none of them still use the v4 provider.
If any do, copy the file into this configuration instead of linking it.

## Action required: remove references to resources phase 1 comments out

**Severity:** Warning

**Resource:** `cloudflare_zone_settings_override`, `cloudflare_workers_secret`, and
any other resource migrated in two phases

Phase 1 comments the resource out and adds a `removed` block. Any output,
local, `depends_on` or `import` in the same module that still refers to it
makes the v4 plan fail with `Reference to undeclared resource`. Each warning
names the reference, file and line. Remove or comment out each one before you
apply phase 1. After phase 2, point it at the resources that replace it: a
`cloudflare_zone_settings_override.<name>` becomes one
`cloudflare_zone_setting.<name>_<setting_id>` per setting.

## Action required: update references to resources the migration removed

**Severity:** Warning

**Resource:** `cloudflare_zone_settings_override`, `cloudflare_workers_secret`, and
any other resource migrated in two phases

The full migration (phase 2, or `--skip-phase-check`) replaced or dropped the
resource, but a reference to it is still in the module, so the plan fails with
`Reference to undeclared resource`. Point each one at the resource that
replaces it. An expression over the whole resource, such as `length()` or
`.id`, has no single replacement and needs a decision.
