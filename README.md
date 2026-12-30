# tf-migrate - Cloudflare Terraform Provider Migration Tool

A CLI tool for automatically migrating Terraform configurations between different versions of the Cloudflare Terraform Provider. State migration is handled by the provider's built-in `UpgradeState`/`MoveState` mechanisms — tf-migrate only transforms config (`.tf` and `.tofu` files).

## Overview

`tf-migrate` helps you upgrade your Terraform infrastructure code by automatically transforming:
- **Configuration files** (`.tf` and `.tofu`) — Updates resource types, attribute names, block structures, and generates import blocks for new v5 resources
- **Provider version** — Automatically updates `required_providers` to the latest v5 version and prints instructions to regenerate the lock file

> **Note:** tf-migrate does not modify Terraform state. State is upgraded automatically by the v5 provider on first `terraform apply` via its built-in `UpgradeState`/`MoveState` support.

For organization and Gateway settings absent from v4's schema, capture the live
API values before migration and restore them into explicit v5 HCL before applying:
see [Preserve Zero Trust settings](docs/zero-trust-settings.md) and the
`preserve-zero-trust-settings --snapshot` command.

### Supported Migration Paths

Every target version below has been live-tested end-to-end against real Cloudflare infrastructure. **v5.30.0 is the only version with no known issues**; every earlier version has at least one (v5.29.0's only one is `cloudflare_address_map`). Critically, **your exact v4 source version changes the result** — `cloudflare_ruleset`'s state-upgrade bug is triggered by two fields (`asset_name`, `content_converter`) that newer v4 releases write to state and older v5 source schemas don't know how to parse. The table below splits by the two starting points that matter; "known issues" counts resources with a confirmed problem at that version, not a pass/fail verdict on the version as a whole.

| Source Version | Target Version | Known issues | Recommendation |
|----------------|-----------------|:---:|---|
| v4.52.5 – v4.52.7 | v5.19.1 | 4 resources | |
| v4.52.5 – v4.52.7 | v5.20.0 | 6 resources | |
| v4.52.5 – v4.52.7 | v5.21.1 | 6 resources | |
| v4.52.5 – v4.52.7 | v5.22.0 | 2 resources | |
| v4.52.5 – v4.52.7 | v5.23.0 | 5 resources | |
| v4.52.5 – v4.52.7 | v5.24.0 – v5.28.1 | — | Not yet validated by this project's test suite |
| v4.52.5 – v4.52.7 | v5.29.0 | 1 resource | Fewest known issues before v5.30.0 |
| v4.52.5 – v4.52.7 | v5.30.0 | **0 resources** | ✓ **Recommended** — no known issues |
| v4.52.8 – v4.52.9 (current latest) | v5.19.1 | 5 resources | |
| v4.52.8 – v4.52.9 (current latest) | v5.20.0 | 7 resources | |
| v4.52.8 – v4.52.9 (current latest) | v5.21.1 | 7 resources | |
| v4.52.8 – v4.52.9 (current latest) | v5.22.0 | 3 resources | |
| v4.52.8 – v4.52.9 (current latest) | v5.23.0 | 6 resources | |
| v4.52.8 – v4.52.9 (current latest) | v5.24.0 – v5.28.1 | — | Not yet validated by this project's test suite |
| v4.52.8 – v4.52.9 (current latest) | v5.29.0 | 1 resource | Fewest known issues before v5.30.0 |
| v4.52.8 – v4.52.9 (current latest) | v5.30.0 | **0 resources** | ✓ **Recommended** — no known issues |

Resources that no released provider can migrate yet are left out of these counts. See the footnotes under [Resource Support by Provider Version](#resource-support-by-provider-version).

**Why two starting points?** `cloudflare_ruleset` migrates cleanly from v4.52.5–v4.52.7 on every target version above (confirmed by live-testing v4.52.5 → v5.19.1 directly), because those v4 releases never write the two problem fields to state in the first place. v4.52.8+ does write them, and the v5 source schema wasn't patched to accept either field until v5.22.0 (and even then, only for `asset_name`; v5.29.0 and later accept both — see footnote 5 under [Resource Support by Provider Version](#resource-support-by-provider-version) for the exact mechanism).

The [Resource Support by Provider Version](#resource-support-by-provider-version) grid below reflects testing from v4.52.8+ (the realistic default, since it's what `~> 4.52.7` style constraints and fresh installs resolve to). If you're specifically on v4.52.5–v4.52.7, read the section immediately below instead — the picture is meaningfully better.

#### Migrating from v4.52.5 – v4.52.7 specifically

4.52.5 is the **minimum version this tool requires** (see [Prerequisites](#minimum-provider-version-v4--v5-only) below), and 4.52.5–4.52.7 is exactly the range that predates both fields behind `cloudflare_ruleset`'s state-upgrade bug. If you haven't bumped your v4 provider past 4.52.7, here's the complete, resource-by-resource picture — not just a count:

| Target Version | Known issues | Which resources, and why |
|---|:---:|---|
| v5.19.1 | 4 | `cloudflare_api_token` (policies can swap on apply — fixed v5.22.0); `cloudflare_d1_database` (no v4→v5 state upgrader exists yet — fixed v5.23.0, tf-migrate works around it from v5.22.0); `cloudflare_address_map` (v4 state with IPs can't be upgraded — fixed v5.30.0, footnote 7); `cloudflare_zero_trust_access_short_lived_certificate` (state can't be upgraded and the certificate is replaced — fixed v5.22.0) |
| v5.20.0 | 6 | adds `cloudflare_load_balancer` + `cloudflare_load_balancer_pool` (`flatten_cname` struct mismatch — fixed v5.22.0) |
| v5.21.1 | 6 | same issues as v5.20.0 |
| v5.22.0 | **2** | `cloudflare_d1_database` and `cloudflare_address_map` — `api_token`, the two `load_balancer*` resources, and `zero_trust_access_short_lived_certificate` are fixed by this version |
| v5.23.0 | 5 | `d1_database` is fixed, but 4 Zero Trust resources regress instead: `zero_trust_device_managed_networks`, `zero_trust_device_profiles`, `zero_trust_local_fallback_domain`, `zero_trust_split_tunnel` (not yet root-caused upstream); `address_map` still fails |
| v5.29.0 | 1 | all four Zero Trust resources from v5.23.0 pass again; only `cloudflare_address_map` remains |
| v5.30.0 | **0** | `cloudflare_address_map` migrates and updates in place |

**Target v5.30.0.** It's the only validated version with no known issues, from either v4 starting point. If you can't move to v5.30.0, v5.29.0's one known issue only matters if you manage `cloudflare_address_map`. Before v5.29.0, v5.22.0 is the next best: its `cloudflare_d1_database` issue has a tf-migrate client-side workaround (see footnote 3 under [Resource Support by Provider Version](#resource-support-by-provider-version)), so **every resource this project tests except `cloudflare_address_map` migrates cleanly from v4.52.5–v4.52.7 at v5.22.0 — including `cloudflare_ruleset`.**

`cloudflare_byo_ip_prefix` is left out of the table above entirely rather than counted as a failure: it requires a real BGP-announced IP prefix, which no test environment has — it's N/A at every version, for every source version, unrelated to any of this.

`cloudflare_cloud_connector_rules` is left out too: no released provider can upgrade its v4 state, so it fails at every version above (footnote 10).

`cloudflare_hostname_tls_setting` is also left out of the table above. No target version can upgrade its v4 state, so it needs a state rm and an import at every version (footnote 12 under [Resource Support by Provider Version](#resource-support-by-provider-version)).

`cloudflare_zero_trust_dns_location` is left out too: no released provider can upgrade its v4 state, so it fails at every version above (footnote 9).

`cloudflare_workers_cron_trigger` is left out too: no released provider can upgrade its v4 state, so it fails at every version above (footnote 11).

> **Empirically confirmed, not just inferred:** we live-tested a direct v4.52.5 → v5.19.1 migration of `cloudflare_ruleset` and `cloudflare_api_token` against real Cloudflare infrastructure. `ruleset` applied with zero references to `asset_name`/`content_converter` anywhere in plan, apply, or error output. The only failure was the already-known, already-documented `api_token` swap bug above — confirming it's unrelated to v4 source version.

### Prerequisites

#### Minimum Provider Version (v4 → v5 only)

For v4 to v5 migrations, you must be running **Cloudflare Provider v4.52.5 or higher** before running tf-migrate. This version introduced critical state migration capabilities required for a successful upgrade.

The tool checks for this in the following order:
1. **`.terraform.lock.hcl`** — The installed provider version (most reliable). Lock files written by Terraform (`registry.terraform.io`) and OpenTofu (`registry.opentofu.org`) are both recognized.
2. **`required_providers` block** — The version constraint in your `.tf` or `.tofu` files (fallback)

If neither is found, or if the version is below 4.52.5, the migration will be blocked with instructions on how to upgrade.

To bypass this check (e.g., for testing or CI), use `--skip-version-check`:

```bash
tf-migrate migrate --source-version v4 --target-version v5 --skip-version-check
```

### Supported Resources (v4 → v5)

<details>
<summary>85+ resources with complete config migration support (click to expand)</summary>

| Product | v4 Resource Type | v5 Resource Type | Kind |
|---------|-----------------|-----------------|------|
| **Accounts** | `cloudflare_account` | `cloudflare_account` | resource |
| | `cloudflare_account_member` | `cloudflare_account_member` | resource |
| | `data.cloudflare_account_roles` | `data.cloudflare_account_roles` | data source |
| | `data.cloudflare_accounts` | `data.cloudflare_accounts` | data source |
| **Addressing** | `cloudflare_byo_ip_prefix` | `cloudflare_byo_ip_prefix` | resource ⚠ |
| | `cloudflare_address_map` | `cloudflare_address_map` | resource |
| | `cloudflare_regional_hostname` | `cloudflare_regional_hostname` | resource |
| | `cloudflare_regional_tiered_cache` | `cloudflare_regional_tiered_cache` | resource |
| **API Shield** | `cloudflare_api_shield` | `cloudflare_api_shield` | resource |
| | `cloudflare_api_shield_operation` | `cloudflare_api_shield_operation` | resource |
| **API Tokens** | `cloudflare_api_token` | `cloudflare_api_token` | resource |
| **Argo** | `cloudflare_argo` | `cloudflare_argo_smart_routing` / `cloudflare_argo_tiered_caching` | resource |
| **Bot Management** | `cloudflare_bot_management` | `cloudflare_bot_management` | resource |
| **Cache** | `cloudflare_tiered_cache` | `cloudflare_tiered_cache` | resource |
| | `cloudflare_zone_cache_reserve` | `cloudflare_zone_cache_reserve` | resource |
| **Certificate Packs** | `cloudflare_certificate_pack` | `cloudflare_certificate_pack` | resource |
| **Cloud Connector** | `cloudflare_cloud_connector_rules` | `cloudflare_cloud_connector_rules` | resource |
| **Custom Hostnames** | `cloudflare_custom_hostname` | `cloudflare_custom_hostname` | resource |
| | `cloudflare_custom_hostname_fallback_origin` | `cloudflare_custom_hostname_fallback_origin` | resource |
| **Custom Pages** | `cloudflare_custom_pages` | `cloudflare_custom_pages` | resource |
| **Custom SSL** | `cloudflare_custom_ssl` | `cloudflare_custom_ssl` | resource |
| **D1** | `cloudflare_d1_database` | `cloudflare_d1_database` | resource |
| **DNS** | `cloudflare_record` | `cloudflare_dns_record` | resource |
| | `cloudflare_zone_dnssec` | `cloudflare_zone_dnssec` | resource |
| **Email Routing** | `cloudflare_email_routing_settings` | `cloudflare_email_routing_settings` | resource |
| | `cloudflare_email_routing_rule` | `cloudflare_email_routing_rule` | resource |
| | `cloudflare_email_routing_catch_all` | `cloudflare_email_routing_catch_all` | resource |
| **Healthchecks** | `cloudflare_healthcheck` | `cloudflare_healthcheck` | resource |
| **Hostname TLS Settings** | `cloudflare_hostname_tls_setting` | `cloudflare_hostname_tls_setting` | resource ⚠ |
| **Hyperdrive** | `cloudflare_hyperdrive_config` | `cloudflare_hyperdrive_config` | resource |
| **IP Access Rules** | `cloudflare_access_rule` | `cloudflare_access_rule` | resource |
| **Leaked Credentials** | `cloudflare_leaked_credential_check` | `cloudflare_leaked_credential_check` | resource |
| | `cloudflare_leaked_credential_check_rule` | `cloudflare_leaked_credential_check_rule` | resource |
| **Lists** | `cloudflare_list` | `cloudflare_list` | resource ⚠ |
| | `cloudflare_list_item` | merged into `cloudflare_list` | resource ⚠ |
| **Load Balancers** | `cloudflare_load_balancer` | `cloudflare_load_balancer` | resource |
| | `cloudflare_load_balancer_monitor` | `cloudflare_load_balancer_monitor` | resource |
| | `cloudflare_load_balancer_pool` | `cloudflare_load_balancer_pool` | resource |
| | `data.cloudflare_load_balancer_pools` | `data.cloudflare_load_balancer_pools` | data source |
| **Logpush** | `cloudflare_logpull_retention` | `cloudflare_logpull_retention` | resource |
| | `cloudflare_logpush_job` | `cloudflare_logpush_job` | resource |
| | `cloudflare_logpush_ownership_challenge` | `cloudflare_logpush_ownership_challenge` | resource |
| **Managed Transforms** | `cloudflare_managed_headers` | `cloudflare_managed_transforms` | resource |
| **mTLS** | `cloudflare_mtls_certificate` | `cloudflare_mtls_certificate` | resource |
| **Notifications** | `cloudflare_notification_policy` | `cloudflare_notification_policy` | resource |
| | `cloudflare_notification_policy_webhooks` | `cloudflare_notification_policy_webhooks` | resource |
| **Observatory** | `cloudflare_observatory_scheduled_test` | `cloudflare_observatory_scheduled_test` | resource |
| **Origin CA** | `cloudflare_origin_ca_certificate` | `cloudflare_origin_ca_certificate` | resource |
| **Origin Pulls** | `cloudflare_authenticated_origin_pulls` | `cloudflare_authenticated_origin_pulls_settings` (without hostname) / `cloudflare_authenticated_origin_pulls` (with hostname) | resource |
| | `cloudflare_authenticated_origin_pulls_certificate` | `cloudflare_authenticated_origin_pulls_certificate` | resource |
| **Page Rules** | `cloudflare_page_rule` | `cloudflare_page_rule` | resource |
| **Pages** | `cloudflare_pages_domain` | `cloudflare_pages_domain` | resource |
| | `cloudflare_pages_project` | `cloudflare_pages_project` | resource |
| **Queues** | `cloudflare_queue` | `cloudflare_queue` | resource |
| **R2** | `cloudflare_r2_bucket` | `cloudflare_r2_bucket` | resource |
| **Rulesets** | `cloudflare_ruleset` | `cloudflare_ruleset` | resource |
| | `data.cloudflare_rulesets` | `data.cloudflare_rulesets` | data source |
| **Snippets** | `cloudflare_snippet` | `cloudflare_snippet` | resource |
| | `cloudflare_snippet_rules` | `cloudflare_snippet_rules` | resource |
| **Spectrum** | `cloudflare_spectrum_application` | `cloudflare_spectrum_application` | resource |
| **Total TLS** | `cloudflare_total_tls` | `cloudflare_total_tls` | resource |
| **Turnstile** | `cloudflare_turnstile_widget` | `cloudflare_turnstile_widget` | resource |
| **URL Normalization** | `cloudflare_url_normalization_settings` | `cloudflare_url_normalization_settings` | resource |
| **Workers** | `cloudflare_worker_script` / `cloudflare_workers_script` | `cloudflare_workers_script` | resource |
| | `cloudflare_worker_route` / `cloudflare_workers_route` | `cloudflare_workers_route` | resource |
| | `cloudflare_worker_domain` / `cloudflare_workers_domain` | `cloudflare_workers_custom_domain` | resource |
| | `cloudflare_worker_cron_trigger` / `cloudflare_workers_cron_trigger` | `cloudflare_workers_cron_trigger` | resource |
| | `cloudflare_workers_kv` | `cloudflare_workers_kv` | resource |
| | `cloudflare_workers_kv_namespace` | `cloudflare_workers_kv_namespace` | resource |
| | `cloudflare_workers_for_platforms_namespace` / `cloudflare_workers_for_platforms_dispatch_namespace` | `cloudflare_workers_for_platforms_dispatch_namespace` | resource |
| | `cloudflare_worker_secret` / `cloudflare_workers_secret` | merged into `cloudflare_workers_script` | resource ⚠ |
| **Zero Trust** | `cloudflare_access_application` / `cloudflare_zero_trust_access_application` | `cloudflare_zero_trust_access_application` | resource |
| | `data.cloudflare_access_application` / `data.cloudflare_zero_trust_access_application` | `data.cloudflare_zero_trust_access_application` | data source |
| | `cloudflare_access_group` / `cloudflare_zero_trust_access_group` | `cloudflare_zero_trust_access_group` | resource ⚠ |
| | `cloudflare_access_identity_provider` / `cloudflare_zero_trust_access_identity_provider` | `cloudflare_zero_trust_access_identity_provider` | resource |
| | `cloudflare_access_mutual_tls_certificate` / `cloudflare_zero_trust_access_mtls_certificate` | `cloudflare_zero_trust_access_mtls_certificate` | resource |
| | `cloudflare_zero_trust_access_mtls_hostname_settings` | `cloudflare_zero_trust_access_mtls_hostname_settings` | resource |
| | `cloudflare_access_policy` | `cloudflare_zero_trust_access_policy` | resource ⚠ |
| | `cloudflare_access_service_token` / `cloudflare_zero_trust_access_service_token` | `cloudflare_zero_trust_access_service_token` | resource |
| | `cloudflare_access_ca_certificate` / `cloudflare_zero_trust_access_short_lived_certificate` | `cloudflare_zero_trust_access_short_lived_certificate` | resource |
| | `cloudflare_access_organization` / `cloudflare_zero_trust_access_organization` | `cloudflare_zero_trust_organization` | resource |
| | `cloudflare_device_managed_networks` / `cloudflare_zero_trust_device_managed_networks` | `cloudflare_zero_trust_device_managed_networks` | resource |
| | `cloudflare_device_posture_integration` / `cloudflare_zero_trust_device_posture_integration` | `cloudflare_zero_trust_device_posture_integration` | resource |
| | `cloudflare_device_posture_rule` / `cloudflare_zero_trust_device_posture_rule` | `cloudflare_zero_trust_device_posture_rule` | resource |
| | `cloudflare_device_settings_policy` / `cloudflare_zero_trust_device_profiles` | `cloudflare_zero_trust_device_default_profile` | resource |
| | `cloudflare_device_dex_test` / `cloudflare_zero_trust_dex_test` | `cloudflare_zero_trust_dex_test` | resource |
| | `cloudflare_dlp_profile` / `cloudflare_zero_trust_dlp_profile` | `cloudflare_zero_trust_dlp_custom_profile` | resource |
| | `cloudflare_zero_trust_dlp_predefined_profile` | `cloudflare_zero_trust_dlp_predefined_profile` | resource |
| | `cloudflare_teams_location` / `cloudflare_zero_trust_dns_location` | `cloudflare_zero_trust_dns_location` | resource |
| | `cloudflare_zero_trust_gateway_certificate` | `cloudflare_zero_trust_gateway_certificate` | resource |
| | `cloudflare_teams_rule` | `cloudflare_zero_trust_gateway_policy` | resource |
| | `cloudflare_teams_account` / `cloudflare_zero_trust_gateway_settings` | `cloudflare_zero_trust_gateway_settings` | resource |
| | `cloudflare_teams_list` / `cloudflare_zero_trust_list` | `cloudflare_zero_trust_list` | resource |
| | `cloudflare_fallback_domain` / `cloudflare_zero_trust_local_fallback_domain` | `cloudflare_zero_trust_device_default_profile_local_domain_fallback` | resource |
| | `cloudflare_split_tunnel` / `cloudflare_zero_trust_split_tunnel` | merged into `cloudflare_zero_trust_device_default_profile` | resource ⚠ |
| | `cloudflare_tunnel` / `cloudflare_zero_trust_tunnel_cloudflared` | `cloudflare_zero_trust_tunnel_cloudflared` | resource |
| | `cloudflare_tunnel_config` / `cloudflare_zero_trust_tunnel_cloudflared_config` | `cloudflare_zero_trust_tunnel_cloudflared_config` | resource |
| | `cloudflare_tunnel_route` / `cloudflare_zero_trust_tunnel_route` | `cloudflare_zero_trust_tunnel_cloudflared_route` | resource |
| | `cloudflare_tunnel_virtual_network` / `cloudflare_zero_trust_tunnel_virtual_network` | `cloudflare_zero_trust_tunnel_cloudflared_virtual_network` | resource |
| **Zones** | `cloudflare_zone` | `cloudflare_zone` | resource |
| | `cloudflare_zone_settings_override` | `cloudflare_zone_setting` (one per setting) | resource |
| | `data.cloudflare_zone` | `data.cloudflare_zone` | data source |
| | `data.cloudflare_zones` | `data.cloudflare_zones` | data source |

⚠ Resources marked with this symbol require manual steps after migration. See [Manual Migration Steps](#manual-migration-steps) below.

</details>

### Resource Support by Provider Version

Every resource above except `cloudflare_total_tls`, the Email Routing resources, `cloudflare_workers_cron_trigger`, `cloudflare_zero_trust_dns_location`, `cloudflare_cloud_connector_rules`, and `cloudflare_hostname_tls_setting` has been live-tested end-to-end (apply v4 config → migrate → apply v5 config → verify stable state, against real Cloudflare infrastructure) against each validated target version in [Supported Migration Paths](#supported-migration-paths). `cloudflare_workers_cron_trigger`, `cloudflare_zero_trust_dns_location`, and `cloudflare_cloud_connector_rules` were checked by planning hand-written v4 state instead, since no released provider can upgrade their state (footnotes 11, 9, and 10). `cloudflare_hostname_tls_setting` has no live test either: its v4 state has to be replaced by hand (footnote 12). The table below shows per-resource, per-version results — ✅ means confirmed clean with no unexpected drift; ❌ means migration fails or produces unresolved drift at that version; N/A means the resource requires infrastructure no test environment has and was excluded from testing entirely. `cloudflare_total_tls` and the Email Routing resources aren't in the per-version table until an e2e run confirms them: `cloudflare_total_tls`'s config migration is a no-op, and its state upgrade was checked with `plan -refresh=false` against v5.19.1 through v5.30.0; the Email Routing resources are waiting on a full matrix run. Provider v5.23.0 through v5.25.0 can't plan `cloudflare_email_routing_settings` at all, migrated or not: `support_subaddress` is in the resource model but not the schema, so every plan fails with `Value Conversion Error`. Use v5.26.0 or later for that resource.

**This grid reflects migrating from Cloudflare Provider v4.52.8 or v4.52.9** (the current latest v4 release). If you're specifically pinned to **v4.52.5, v4.52.6, or v4.52.7**, `cloudflare_ruleset`'s row below is more pessimistic than your real result — see footnote 5 for the confirmed, better outcome for that source range. Every other row is identical regardless of which v4.52.x version you start from.

<details>
<summary>Full per-version resource support grid (click to expand)</summary>

| Product | Resource | v5.19.1 | v5.20.0 | v5.21.1 | v5.22.0 | v5.23.0 | v5.29.0 | v5.30.0 |
|---|---|:---:|:---:|:---:|:---:|:---:|:---:|:---:|
| **Accounts** | `cloudflare_account` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_account_member` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `data.cloudflare_account_roles` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `data.cloudflare_accounts` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Addressing** | `cloudflare_byo_ip_prefix` | N/A¹ | N/A¹ | N/A¹ | N/A¹ | N/A¹ | N/A¹ | N/A¹ |
| | `cloudflare_address_map` | ❌⁷ | ❌⁷ | ❌⁷ | ❌⁷ | ❌⁷ | ❌⁷ | ✅ |
| | `cloudflare_regional_hostname` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_regional_tiered_cache` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **API Shield** | `cloudflare_api_shield` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_api_shield_operation` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **API Tokens** | `cloudflare_api_token` | ❌² | ❌² | ❌² | ✅ | ✅ | ✅ | ✅ |
| **Argo** | `cloudflare_argo` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Bot Management** | `cloudflare_bot_management` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Cache** | `cloudflare_tiered_cache` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Certificate Packs** | `cloudflare_certificate_pack` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Cloud Connector** | `cloudflare_cloud_connector_rules` | ❌¹⁰ | ❌¹⁰ | ❌¹⁰ | ❌¹⁰ | ❌¹⁰ | ❌¹⁰ | ❌¹⁰ |
| **Custom Hostnames** | `cloudflare_custom_hostname` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_custom_hostname_fallback_origin` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Custom Pages** | `cloudflare_custom_pages` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Custom SSL** | `cloudflare_custom_ssl` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **D1** | `cloudflare_d1_database` | ❌³ | ❌³ | ❌³ | ❌³ | ✅ | ✅ | ✅ |
| **DNS** | `cloudflare_record` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zone_dnssec` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Healthchecks** | `cloudflare_healthcheck` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Hostname TLS Settings** | `cloudflare_hostname_tls_setting` | ❌¹² | ❌¹² | ❌¹² | ❌¹² | ❌¹² | ❌¹² | ❌¹² |
| **Hyperdrive** | `cloudflare_hyperdrive_config` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **IP Access Rules** | `cloudflare_access_rule` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Leaked Credentials** | `cloudflare_leaked_credential_check` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_leaked_credential_check_rule` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Lists** | `cloudflare_list` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_list_item` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Load Balancers** | `cloudflare_load_balancer` | ✅ | ❌⁴ | ❌⁴ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_load_balancer_monitor` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_load_balancer_pool` | ✅ | ❌⁴ | ❌⁴ | ✅ | ✅ | ✅ | ✅ |
| | `data.cloudflare_load_balancer_pools` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Logpush** | `cloudflare_logpull_retention` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_logpush_job` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_logpush_ownership_challenge` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Managed Transforms** | `cloudflare_managed_headers` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **mTLS** | `cloudflare_mtls_certificate` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Notifications** | `cloudflare_notification_policy` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_notification_policy_webhooks` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Observatory** | `cloudflare_observatory_scheduled_test` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Origin CA** | `cloudflare_origin_ca_certificate` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Origin Pulls** | `cloudflare_authenticated_origin_pulls` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_authenticated_origin_pulls_certificate` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Page Rules** | `cloudflare_page_rule` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Pages** | `cloudflare_pages_domain` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_pages_project` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Queues** | `cloudflare_queue` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **R2** | `cloudflare_r2_bucket` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Rulesets** | `cloudflare_ruleset` | ❌⁵ | ❌⁵ | ❌⁵ | ❌⁵ | ❌⁵ | ✅ | ✅ |
| | `data.cloudflare_rulesets` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Snippets** | `cloudflare_snippet` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_snippet_rules` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Spectrum** | `cloudflare_spectrum_application` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Turnstile** | `cloudflare_turnstile_widget` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **URL Normalization** | `cloudflare_url_normalization_settings` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Workers** | `cloudflare_workers_script` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_workers_route` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_workers_custom_domain`⁸ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_workers_cron_trigger` | ❌¹¹ | ❌¹¹ | ❌¹¹ | ❌¹¹ | ❌¹¹ | ❌¹¹ | ❌¹¹ |
| | `cloudflare_workers_kv` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_workers_kv_namespace` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_workers_for_platforms_dispatch_namespace` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_workers_secret` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Zero Trust** | `cloudflare_zero_trust_access_application` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_access_group` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_access_identity_provider` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_access_mtls_certificate` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_access_mtls_hostname_settings` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_access_policy` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_access_service_token` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_organization` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_device_managed_networks` | ✅ | ✅ | ✅ | ✅ | ❌⁶ | ✅ | ✅ |
| | `cloudflare_zero_trust_device_posture_integration` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_device_posture_rule` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_device_profiles` | ✅ | ✅ | ✅ | ✅ | ❌⁶ | ✅ | ✅ |
| | `cloudflare_zero_trust_dex_test` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_dns_location` | ❌⁹ | ❌⁹ | ❌⁹ | ❌⁹ | ❌⁹ | ❌⁹ | ❌⁹ |
| | `cloudflare_zero_trust_dlp_custom_profile` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_dlp_predefined_profile` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_gateway_certificate` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_gateway_policy` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_gateway_settings` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_list` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_local_fallback_domain` | ✅ | ✅ | ✅ | ✅ | ❌⁶ | ✅ | ✅ |
| | `cloudflare_zero_trust_split_tunnel` | ✅ | ✅ | ✅ | ✅ | ❌⁶ | ✅ | ✅ |
| | `cloudflare_zero_trust_tunnel_cloudflared` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_tunnel_cloudflared_config` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_tunnel_cloudflared_route` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zero_trust_tunnel_cloudflared_virtual_network` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Zones** | `cloudflare_zone` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `cloudflare_zone_setting` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `data.cloudflare_zone` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| | `data.cloudflare_zones` | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |

1. Requires a real BGP-announced IP prefix registered with Cloudflare; not something any test environment has access to — excluded from live testing entirely, not version-related. Unlike the other resources on this list, this isn't about missing secrets/config — it needs real infrastructure procurement.
2. `full_example`'s `policies` values could swap on apply (`Provider produced inconsistent result after apply`); fixed v5.22.0.
3. No v4→v5 state upgrader existed until v5.22.0 (tf-migrate ships a client-side workaround making v5.22.0 usable); provider's own fix landed v5.23.0.
4. `flatten_cname` struct/object mismatch — regression introduced v5.20.0, fixed v5.22.0.
5. State upgrade fails outright for **any ruleset with an `action_parameters` block** (used by common rule types like URL rewrites, cache settings, and headers) — not just rulesets that explicitly configure `asset_name`/`content_converter`. Terraform always writes optional attributes to state, null or not, and v4 started writing these two keys in its last two releases: `asset_name` in **v4.52.8** and `content_converter` in **v4.52.9** (the current latest v4 release). The v5 source schema wasn't patched to accept `asset_name` until v5.22.0, and still doesn't accept `content_converter` as of v5.23.0 — so this fails on every released v5 through v5.27.0 **if your v4 state contains either field**. v5.29.0 and later accept both fields and pass. **If you're on v4.52.5–v4.52.7, your state never contains these keys, so this bug cannot occur for you at all** — see [Migrating from v4.52.5 – v4.52.7 specifically](#migrating-from-v4525--v4527-specifically) above for the complete picture, empirically confirmed. No config-level workaround once it does apply. See the [Cloudflare Provider v5 Upgrade Guide](https://github.com/cloudflare/terraform-provider-cloudflare/blob/main/docs/guides/version-5-upgrade.md#cloudflare_ruleset) for details.
6. `service_mode_v2` schema gained new fields at v5.23.0; upgrading state written by earlier providers fails. Not yet root-caused upstream. Passes at v5.29.0 and later.
7. Before v5.30.0 the provider can't upgrade v4 state for an address map with `ips` and plans a replacement when `ips` or `memberships` change ([provider #7299](https://github.com/cloudflare/terraform-provider-cloudflare/issues/7299)); v5.30.0 upgrades the state and updates both in place. Excluded from the matrix before v5.30.0. The e2e fixture is an address map with no IPs or memberships. See [`internal/resources/address_map/README.md`](internal/resources/address_map/README.md).
8. ✅ covers configs written with `cloudflare_worker_domain`. tf-migrate also migrates the plural v4 alias `cloudflare_workers_domain` and writes a `moved {}` block for it, but no released v5 provider, up to and including v5.30.0, can move state from that name: the resource's `MoveState` only accepts `cloudflare_worker_domain`, so plan fails on the alias's `moved {}` block until the provider accepts both names. tf-migrate warns about each such block with a `removed {}` plus `import {}` workaround; see [DIAGNOSTICS.md](DIAGNOSTICS.md#action-required-replace-the-moved-block-for-cloudflare_workers_custom_domain). This comes from reading the provider source, not from a live run.
9. No released provider can upgrade v4 DNS location state: v4 stores `endpoints` and its `ipv4`, `ipv6`, `doh`, and `dot` entries as one-element lists, and v5 decodes them as objects, so the upgrade fails. v5 also can't move state from `cloudflare_teams_location`. tf-migrate migrates the config, but the apply fails until the provider ships a state upgrader. Confirmed by planning hand-written v4 state without refresh against every version in this grid and v5.19.0; excluded from the matrix. See [`internal/resources/zero_trust_dns_location/README.md`](internal/resources/zero_trust_dns_location/README.md).
10. No released provider can upgrade v4 Cloud Connector rules state: v4 writes schema version 1, and v5 only has an upgrader for version 0, so on v5.20.0 and later the plan fails with "Terraform was expecting an implementation for version 1 upgrade." v5.19.0 and v5.19.1 instead reject the state as created by a newer provider version. tf-migrate migrates the config, but the apply fails until the provider ships a state upgrader. Confirmed by planning hand-written v4 state without refresh against every version in this grid and v5.19.0; excluded from the matrix. See [`internal/resources/cloud_connector_rules/README.md`](internal/resources/cloud_connector_rules/README.md).
11. No released provider can upgrade v4 cron trigger state: v4 stores `schedules` as a set of strings and v5 decodes it as a list of `{ cron }` objects, so the upgrade fails. v5 also can't move state from `cloudflare_worker_cron_trigger`. tf-migrate migrates the config, but the apply fails until the provider ships a state upgrader. Confirmed by planning hand-written v4 state without refresh against every version in this grid and v5.19.0; excluded from the matrix. See [`internal/resources/workers_cron_trigger/README.md`](internal/resources/workers_cron_trigger/README.md).
12. The v5 provider can't upgrade v4 state for this resource (the state upgrader is the same in v5.19.0 and v5.30.0). It reads v4 state with the v5 schema, so the string `value` doesn't decode as a dynamic value and `setting_id` comes out empty. Each resource needs a `terraform state rm` and an `import {}` with v5, so the matrix excludes it. See [`internal/resources/hostname_tls_setting/README.md`](internal/resources/hostname_tls_setting/README.md).

</details>

## Installation

### Pre-built Binaries

Download the latest release from the [GitHub Releases](https://github.com/cloudflare/tf-migrate/releases) page. Binaries are available for Linux, macOS, Windows, and FreeBSD on both amd64 and arm64.

### Building from Source

```bash
git clone https://github.com/cloudflare/tf-migrate
cd tf-migrate
make
# Binary is available at ./bin/tf-migrate
```

**Requirements:** Go 1.25+, Make

## Usage

### Basic Migration

Migrate all Terraform files in the current directory:

```bash
tf-migrate migrate --source-version v4 --target-version v5
```

### Migrate a Specific Directory

```bash
tf-migrate migrate --config-dir ./terraform --source-version v4 --target-version v5
```

### Dry Run (Preview Only)

Preview changes without modifying any files:

```bash
tf-migrate migrate --dry-run --source-version v4 --target-version v5
```

### Migrate Specific Resources Only

```bash
tf-migrate migrate \
  --resources dns_record,zero_trust_list \
  --source-version v4 \
  --target-version v5
```

### Output to a Different Directory

```bash
tf-migrate migrate \
  --config-dir ./terraform \
  --output-dir ./terraform-v5 \
  --source-version v4 \
  --target-version v5
```

### Recursive Migration (Module Structures)

```bash
tf-migrate migrate --recursive --source-version v4 --target-version v5
```

### Verbose Output

Show per-file progress, rename tables, and cross-file reference details:

```bash
tf-migrate migrate -v --source-version v4 --target-version v5
```

## What tf-migrate Does Automatically

After a successful migration, tf-migrate:

1. **Transforms all `.tf` and `.tofu` files** — resource renames, attribute changes, block restructuring, `moved {}` blocks, `import {}` blocks
2. **Updates the provider version** in `required_providers` to the latest v5 release (fetched from GitHub, falls back to a known-good version)
3. **Prints next-step instructions** for regenerating the lock file:
   ```
   terraform init -upgrade -backend=false
   ```
4. **Handles `zone_settings_override` automatically** via phased migration — see [Phased Migration](#phased-migration-zone_settings_override) below
5. **Migrates app-scoped Access policies without recreating them** via phased migration — see [Phased Migration (app-scoped Access policies)](#phased-migration-app-scoped-access-policies) below

## Phased Migration (`zone_settings_override`)

`cloudflare_zone_settings_override` has no schema in the v5 provider. In Atlantis-managed workspaces, `terraform state rm` is typically disabled for safety, making manual state cleanup impossible.

tf-migrate handles this automatically in two phases:

### Phase 1 (first run — detected automatically)

tf-migrate detects `zone_settings_override` resources and modifies the `.tf` or `.tofu` file in-place:
- **Comments out** each `cloudflare_zone_settings_override` resource block with a `# tf-migrate: ` prefix
- **Appends** a `removed { lifecycle { destroy = false } }` block after each commented block

Terraform only sees the `removed {}` blocks (the resource is a comment), so there is no coexistence error. The v4 provider processes the `removed {}` blocks on `terraform plan`/`apply`, dropping the state entries without touching any infrastructure.

```hcl
# tf-migrate: resource "cloudflare_zone_settings_override" "example" {
# tf-migrate:   zone_id = var.zone_id
# tf-migrate:   settings {
# tf-migrate:     always_online = "on"
# tf-migrate:   }
# tf-migrate: }

removed {
  from = cloudflare_zone_settings_override.example
  lifecycle {
    destroy = false
  }
}
```

**User workflow:**
1. Commit and push the modified `.tf` and `.tofu` files
2. Atlantis plans and applies using the **current (v4) provider** — `removed {}` blocks drop the state entries
3. Re-run `tf-migrate migrate` in the same directory

### Phase 2 (second run — detected automatically)

tf-migrate detects the commented-out blocks and asks:

```
Did you apply the v4 config and remove the resources from state? [y/N]:
```

On confirmation:
- Uncomments the resource blocks (strips `# tf-migrate: ` prefix)
- Removes the `removed {}` blocks
- Runs the full v4→v5 migration

### No `zone_settings_override`?

If your workspace doesn't use `cloudflare_zone_settings_override`, nothing changes — single-pass migration as normal.

## Phased Migration (app-scoped Access policies)

A v4 `cloudflare_access_policy` (or `cloudflare_zero_trust_access_policy`) with `application_id` is an app-scoped policy. v5 has no app-scoped policy. The v5 `cloudflare_zero_trust_access_policy` only manages reusable policies, attached to an application through its `policies` attribute.

Two shortcuts both plan as `0 to destroy` but don't work:
- **Inlining the policy in the application:** gives every policy a new ID and deletes the old one.
- **Importing the app-scoped policy directly:** works, but its first update fails with 404.

tf-migrate keeps every policy ID instead. Run `tf-migrate migrate` once per step and apply in between. tf-migrate detects which step a directory is at.

| Step | Run | Apply with | Expected plan |
|------|-----|------------|---------------|
| 1. Record | `tf-migrate migrate` | v4 provider | `1 to add` (`terraform_data.tf_migrate_access_policies`); the output lists each policy ID |
| Check | `terraform output -json tf_migrate_access_policies > ids.json`<br>`tf-migrate make-access-policies-reusable --check --ids ids.json --config-dir .` | — | read-only; commit the `tf-migrate-access-policies-check.json` it writes |
| 2. Remove from state | `tf-migrate migrate` | v4 provider | `0 to add, 0 to change, 0 to destroy`; each policy "will no longer be managed" |
| 3. Make reusable | `tf-migrate make-access-policies-reusable --ids ids.json --config-dir .` | — | **can't be undone** (see below); asks first; commit the updated check file |
| 4. Migrate to v5 | `tf-migrate migrate` (confirm step 2 was applied) | v5 provider | `N to import, 0 to add, 0 to destroy`; the next plan shows `No changes` |

tf-migrate prints the exact commands at each step, with the paths for a module.

**What each step writes:**
- **Step 1** writes `tf-migrate-access-policies.tf`. It records each policy's `id`, `application_id`, `account_id` and `precedence` in a `terraform_data` resource and an `output`.
- **Check** lists, for each recorded application, the policies attached to it in Cloudflare, and compares their IDs with the record. Step 4 writes the application's complete `policies` list from the record, so a policy attached in Cloudflare but not in the record would be detached: one in another module, one behind a literal `application_id`, or one created in the dashboard. For such an application the check names each extra policy, changes nothing and exits non-zero. Then either bring the policy into the record (define it next to its application; if it is in another module, move it into the application's module), delete it or remove it from the application in Cloudflare if it isn't needed, or re-run the check with `--skip-app <application ID>` to leave that application on the manual path. A skip is kept by later checks; to undo it, delete the check file and run the check again (before step 2 only). If an application can't be reached (an API error), the check says so, changes nothing and leaves the check file alone; re-run it. The result goes to `tf-migrate-access-policies-check.json`, next to the record. Step 2 runs only when it covers every recorded policy. A skipped application's policies are taken out of the record, so step 2 first rewrites the record and asks for one more v4 apply.
- **Step 2** comments the policies out with `# tf-migrate: `, adds `removed { lifecycle { destroy = false } }` for each, and freezes the record with `ignore_changes` and `prevent_destroy`. The values stay in state. `prevent_destroy` makes a `taint` or `-replace` of the record fail instead of emptying it.
- **Step 3** repeats the check, then calls `make_reusable` for each policy of a complete application, one at a time, and verifies each. It marks each one in the check file; step 4 runs only when every policy it would restore is marked. After step 2 the set of phased policies is fixed: a later `--check` only reports, and no application can be skipped any more. The policy keeps its ID, stays attached to its application at the same precedence, and its rules don't change. Policies that are already reusable are skipped, so it is safe to re-run. It asks before converting; `--yes` skips the question (for CI). For a zone application, it first checks that the recorded account serves the policy (`GET /accounts/<account>/access/apps/<app>/policies/<id>`). If not, for example when the zone is in another account, it converts nothing for that policy and says why, because the converted policy couldn't be verified or imported. `--dry-run` only checks. Credentials: `CLOUDFLARE_API_TOKEN`, or `CLOUDFLARE_EMAIL` and `CLOUDFLARE_API_KEY`.
- **Step 4** restores each policy as `cloudflare_zero_trust_access_policy`, with an `import` block whose ID is read from the record. It lists the policies on the application's `policies` in precedence order. When a precedence isn't an integer literal (`for_each`, a variable or a local), the list sorts by the recorded precedence. A zone policy gets `account_id = data.cloudflare_zone.tf_migrate_access_policies_<policy>.account.id`, and step 4 writes that v5 data source next to it. In step 4's plan, the application shows `policies` entries changing to `null` for `name`, `decision`, `include` and other fields. That's expected: v5 keeps only `id` and `precedence` for referenced policies in state, and nothing changes in Cloudflare.

**Step 3 can't be undone.** Steps 1 and 2 only change config and state: revert the commits and restore the state backup from before step 2 (or import the policies again with the v4 provider) to go back. Step 3 changes the policies in Cloudflare. The API has no way to make a reusable policy application-scoped again, and a state backup or git revert doesn't restore it. After step 3, finish with step 4; going back to managing these policies with the v4 provider isn't supported. Run `make-access-policies-reusable --dry-run` first.

After the step 4 apply, delete the `import` blocks. Keep `tf-migrate-access-policies.tf` if an application's `policies` still reads from it: for `for_each` policies, or a precedence that isn't an integer literal, the list sorts by the recorded precedence (`terraform_data.tf_migrate_access_policies.output.<name>`). `prevent_destroy` protects it from a `taint` or `-replace`. Otherwise delete it too (and, for a module, the root's `tf-migrate-access-policies-<module>.tf`). Removing the file removes `prevent_destroy` with it, and destroying the `terraform_data` changes nothing in Cloudflare.

If an application becomes incomplete after step 2 (a policy attached in the dashboard), the check names it and step 4 waits. Remove that policy from the application, or delete it, and re-run `make-access-policies-reusable`; you can create it again as a reusable policy after step 4.

Not covered: a policy attached to an application after step 3 and before the step 4 apply. Don't change the applications' policies in the dashboard during the migration.

**Supported:**
- policies with `account_id` or `zone_id`. For `zone_id`, step 1 records the zone's account (v4 `data "cloudflare_zone"`), and step 4 reads it from the v5 `data "cloudflare_zone"`.
- single policies and `for_each` policies
- policies in the root module, and in a local module (`source = "./..."`) called once, without `count` or `for_each`, from the root. For a module, run with `--recursive` from the root. The root gets `tf-migrate-access-policies-<module>.tf`, which re-exports the record as `output "tf_migrate_access_policies_<module>"` and, in step 4, holds the `import` blocks. Import blocks are only allowed in the root module.
- `application_id` must reference an application resource in the same module, for example `cloudflare_access_application.app.id`. The application must not use `count` or `for_each`.

Other app-scoped policies keep the manual path: a `removed {}` block with the original policy as comments, and an `ACTION REQUIRED` message. tf-migrate prints the reason for each. That covers:
- `count` policies
- a literal or module-output `application_id` (the check catches it if it is on a phased application)
- an `application_id` on an instance of an application with `count` or `for_each`
- a `for_each` zone policy with a per-instance `zone_id`
- modules that are called more than once, called with `count` or `for_each`, or nested
- a directory that looks like a module run on its own: no caller inside `--config-dir`, and no `provider` block, backend, `.terraform.lock.hcl` or `terraform.tfstate`. If `--config-dir` is the root module, pass `--root-module`.
- two app-scoped policies with the same name under the two v4 type names

The decision is per application, all or nothing. Step 4 writes the application's complete `policies` list, and a policy missing from it would be detached on apply. So every policy of an application takes the manual path when:
- any of its policies is unsupported
- the application already sets `policies`
- the check skipped it (`--skip-app`)

Before step 2, remove anything else that refers to a phased policy (an `output`, `depends_on`, a local). Step 2 removes the policies from config, so those references would fail the plan. Step 1 lists them, and step 2 waits until they are gone. `moved` blocks are ignored; leftover `import` blocks count.

`--dry-run` at step 4 only lists the files it would restore, because step 4 has to restore the commented-out blocks on disk before it can migrate them.

`--skip-phase-check` skips phasing, so app-scoped policies take the manual path too.

---

## Manual Migration Steps

tf-migrate automates the vast majority of migrations, but some resources cannot be fully migrated automatically. When manual intervention is required, tf-migrate:

1. **Prints a warning to stdout** during the migration run describing what needs to be done and where to find the required values.
2. **Leaves a `# MIGRATION WARNING:` comment** directly in the affected `.tf` or `.tofu` file at the exact location that needs attention.

Example warning in a migrated file:

```hcl
resource "cloudflare_byo_ip_prefix" "example" {
  account_id = var.account_id
  # MIGRATION WARNING: This resource requires manual intervention to add v5
  # required fields 'asn' and 'cidr'. Find values in Cloudflare Dashboard →
  # Manage Account → IP Addresses → IP Prefixes. See migration documentation
  # for details.
}
```

Search your migrated files for `MIGRATION WARNING` to find all locations that need attention:

```bash
grep -rn "MIGRATION WARNING" ./terraform
```

For full details on what changed between v4 and v5, refer to the [Cloudflare Provider v5 Migration Guide](https://github.com/cloudflare/terraform-provider-cloudflare/blob/main/docs/guides/version-5-migration.md).

## Verifying Drift After Migration

After running `tf-migrate migrate` and switching to the v5 provider, run `terraform plan` to see what changes Terraform detects. Some changes are **expected** — known, safe differences between how v4 and v5 providers represent state. Others are **unexpected** and require attention before applying.

`tf-migrate verify-drift` reads your plan output and classifies each change.

### Workflow

```bash
# 1. Migrate your configuration
tf-migrate migrate --source-version v4 --target-version v5

# 2. Initialize the v5 provider
terraform init -upgrade -backend=false

# 3. Capture the plan output
terraform plan > plan.txt

# 4. Verify the drift
tf-migrate verify-drift --file plan.txt
```

### Example Output

**All drift is expected (exit code 0):**

```
Cloudflare Terraform Migration - Drift Verification
====================================================
Plan file:          plan.txt
Resources detected: dns_record, zone_setting

✓ Exempted Changes  (3 change(s) are expected and safe to ignore)
────────────────────────────────────────────────────
Rule: computed_value_refreshes
  "Ignore attributes that refresh to 'known after apply'"
  module.dns_record.cloudflare_dns_record.example:
    ~ ttl = (known after apply)

✓ No unexpected drift
────────────────────────────────────────────────────

====================================================
Result: ✓ MIGRATION LOOKS GOOD
  No unexpected drift detected
```

**Unexpected drift found (exit code 1):**

```
Cloudflare Terraform Migration - Drift Verification
====================================================
Plan file:          plan.txt
Resources detected: dns_record

✓ No exempted changes
────────────────────────────────────────────────────

✗ Unexpected Drift  (1 change(s) require attention)
────────────────────────────────────────────────────
  module.dns_record.cloudflare_dns_record.example:
    ~ value = "old-value" -> "new-value"

====================================================
Result: MIGRATION NEEDS ATTENTION
  1 unexpected change(s) require review
```

### Understanding the Results

| Section | Meaning |
|---------|---------|
| **Exempted Changes** | Known, safe differences between v4 and v5 providers. These do not require action — they will stabilise on the next `terraform apply`. |
| **Unexpected Drift** | Changes not accounted for by any known exemption. Review each one before applying. |

### Exit Codes

| Code | Meaning |
|------|---------|
| `0` | All drift is expected, or no changes detected. Safe to proceed. |
| `1` | Unexpected drift found. Review the output before running `terraform apply`. |

Use in CI pipelines:

```bash
terraform plan > plan.txt
tf-migrate verify-drift --file plan.txt || exit 1
```

---

## Migrating an Atlantis-Managed Workspace

This section covers migrating a Terraform workspace that uses [Atlantis](https://www.runatlantis.io/) for CI/CD. The key constraints are:

- **You cannot run `terraform init -upgrade` in Atlantis** — Atlantis runs its own `terraform init` as part of its workflow and does not support remote flags.
- **The remote state backend is typically unreachable from your local machine** — running `terraform init` locally will fail if the backend requires network access inside a private environment.
- **The `.terraform.lock.hcl` must be committed with v5 hashes** — Atlantis uses the lock file as-is and will not upgrade providers on its own.

### Prerequisites

- `tf-migrate` binary (see [Installation](#installation))
- Terraform CLI installed locally (same version as used in Atlantis — check `terraform_version` in `atlantis.yaml`)
- Access to the Git repository

### Step-by-step

#### 1. Run tf-migrate against your config directory

```bash
tf-migrate migrate \
  --config-dir ./tf/your-workspace \
  --source-version v4 \
  --target-version v5 \
  --no-backup
```

When `foo.tf` and `foo.tofu` sit in the same directory, Terraform loads only `foo.tf` and OpenTofu loads only `foo.tofu`. tf-migrate migrates both. Keep the two in sync: where they differ, some steps are left for you to do by hand, with a warning.

tf-migrate transforms all `.tf` and `.tofu` files in-place and prints a summary of:
- Resources renamed
- Cross-file references updated
- Warnings for anything requiring manual follow-up
- Provider version updated (with lock file regeneration instructions)

Review the warnings carefully before proceeding.

#### 2. Handle `zone_settings_override` (if applicable)

If your workspace uses `cloudflare_zone_settings_override`, tf-migrate automatically enters **phased migration** (see [Phased Migration](#phased-migration-zone_settings_override)):

- On the **first run**, tf-migrate comments out the resource blocks and adds `removed {}` blocks
- Commit and push — Atlantis applies with the v4 provider, dropping the state entries
- On the **second run**, tf-migrate detects the commented blocks, prompts for confirmation, and completes the full migration

No `terraform state rm` required.

If the workspace has app-scoped Access policies (`cloudflare_access_policy` with `application_id`), the first run instead writes the policy record. Apply it, then continue with the steps in [Phased Migration (app-scoped Access policies)](#phased-migration-app-scoped-access-policies). Any `zone_settings_override` phase 1 happens in the same run as the policies' step 2.

#### 3. Regenerate `.terraform.lock.hcl` locally with `-backend=false`

tf-migrate prints this instruction at the end of every migration. Because the remote backend is not reachable locally, use `-backend=false` to skip it:

```bash
cd ./tf/your-workspace
terraform init -upgrade -backend=false
```

> **Why `-backend=false`?** Without it, Terraform tries to initialise the remote backend, which fails if the backend endpoint is only reachable from within your CI environment.

#### 4. Commit everything together

```bash
git add tf/your-workspace/
git commit -m "migrate your-workspace from cloudflare provider v4 to v5"
```

The commit should include:
- All modified `.tf` and `.tofu` files
- The file with your `required_providers` block (for example `main.tf` or `versions.tofu`), with the new provider version (updated automatically by tf-migrate)
- Updated `.terraform.lock.hcl` with v5 hashes

#### 5. Push and let Atlantis plan

Atlantis will pick up the committed lock file, download the v5 provider, and run `terraform plan`. The plan output will reflect the migrated v5 config.

---

### Why the lock file matters

Atlantis uses the committed `.terraform.lock.hcl` to pin provider versions. If the lock file still references the old v4 provider, Atlantis will download and use the v4 provider even if `main.tf` specifies a v5 version — causing the entire plan to fail with schema errors like:

```
Error: Invalid resource type
  The provider cloudflare/cloudflare does not support resource type "cloudflare_dns_record".
```

This is the most common mistake when migrating an Atlantis workspace. Always regenerate and commit the lock file as part of the migration.

---

### Summary

| Step | Where | What |
|------|-------|------|
| 1. Run tf-migrate | Local | Transform `.tf` and `.tofu` files, update provider version |
| 2. Phase 1 (if `zone_settings_override`) | Local → Git → Atlantis | Commit commented blocks, Atlantis drops state entries |
| 3. Run tf-migrate again (if phase 1 ran) | Local | Confirm apply succeeded, complete full v5 migration |
| (if app-scoped Access policies) | Local → Git → Atlantis | Record MR, `make-access-policies-reusable --check`, remove-from-state MR, `make-access-policies-reusable`, then v5 MR. See [Phased Migration (app-scoped Access policies)](#phased-migration-app-scoped-access-policies) |
| 4. `terraform init -upgrade -backend=false` | Local | Regenerate lock file with v5 hashes |
| 5. Commit all changes | Local | `.tf` and `.tofu` files (including the one with `required_providers`) + `.terraform.lock.hcl` |
| 6. Push | Git | Atlantis picks up the v5 lock file and plans |

---

## Command Reference

### Global Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--config-dir` | Current directory | Directory containing Terraform configuration files |
| `--source-version` | `v4` | Source provider version (e.g., `v4`) |
| `--target-version` | `v5` | Target provider version (e.g., `v5`) |
| `--resources` | All resources | Comma-separated list of resources to migrate |
| `--dry-run` | `false` | Preview changes without modifying files |
| `--log-level` | `warn` | Log level: `debug`, `info`, `warn`, `error`, `off` |

### `migrate` Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--output-dir` | In-place | Output directory for migrated files |
| `--backup` | `true` | Create backups of original files before migration |
| `--no-backup` | `false` | Skip creating backup files (alias for `--backup=false`) |
| `--recursive` | `false` | Recursively process subdirectories |
| `--skip-phase-check` | `false` | Skip the phased migration confirmation prompt and run the full migration directly (for CI/non-interactive use) |
| `--root-module` | `false` | Treat `--config-dir` as a root module for the app-scoped Access policy migration, even without a provider block, backend, lock file or state file |
| `--skip-version-check` | `false` | Skip the minimum provider version check (for testing/CI only). Only applies to v4→v5 migrations. |
| `--target-provider-version` | _(auto-detected)_ | Explicit provider version to write into `required_providers` (e.g. `5.19.0-beta.3`). Bypasses the GitHub API lookup — useful in CI or air-gapped environments where the API is unreachable. |
| `-v` / `--verbose` | `false` | Show verbose output: per-file progress, rename tables, and all diagnostics |
| `-q` / `--quiet` | `false` | Suppress warnings, only show errors |

### `make-access-policies-reusable` Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--ids` | Required | JSON from `terraform output -json tf_migrate_access_policies` (for a module, `tf_migrate_access_policies_<module>`) |
| `--config-dir` | `.` | Directory with `tf-migrate-access-policies.tf` (for a module, the module's directory); the check file is written there |
| `--check` | `false` | Read-only: check that every policy attached to each recorded application is in the record (before step 2) |
| `--skip-app` | — | Application ID to leave on the manual path; repeatable; only with `--check` |
| `--api-url` | `https://api.cloudflare.com/client/v4` | Cloudflare API base URL |
| `--dry-run` | `false` | Only check which policies would be converted; writes nothing |

### `verify-drift` Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--file` | Required | Path to `terraform plan` output file |

---

## Contributing

We welcome contributions! See [CONTRIBUTING.md](CONTRIBUTING.md) for development setup, how to add a new resource transformer, testing instructions, and pull request guidelines.

## Reporting Issues

- **Bug reports** — [Open a bug report](https://github.com/cloudflare/tf-migrate/issues/new?template=bug_report.yml). Include the tf-migrate version, the input `.tf` configuration, and the actual vs expected output.
- **Feature requests** — [Open a feature request](https://github.com/cloudflare/tf-migrate/issues/new?template=feature_request.yml).
- **Security vulnerabilities** — See [SECURITY.md](SECURITY.md) for responsible disclosure instructions. Do **not** open a public issue for security vulnerabilities.

## License

This project is licensed under the [Apache License 2.0](LICENSE).
