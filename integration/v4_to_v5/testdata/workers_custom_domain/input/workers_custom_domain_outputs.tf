# References to both v4 names from another file are rewritten to the v5 type.
output "cftftest_legacy_hostname" {
  value = cloudflare_worker_domain.example.hostname
}

output "cftftest_alias_hostname" {
  value = cloudflare_workers_domain.cftftest_alias.hostname
}
