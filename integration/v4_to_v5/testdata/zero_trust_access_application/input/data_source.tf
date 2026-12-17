# Data source lookups. v4 looked the application up by name or domain; v5
# moves the lookup into filter, with exact = true to keep v4's exact match.
data "cloudflare_access_application" "by_name" {
  account_id = var.cloudflare_account_id
  name       = cloudflare_access_application.resourcename_opt1.name
}

data "cloudflare_zero_trust_access_application" "by_domain" {
  account_id = var.cloudflare_account_id
  domain     = cloudflare_zero_trust_access_application.resourcename_opt2.domain
}

# References to the deprecated v4 name are renamed in other blocks too.
output "access_application_by_name_aud" {
  value = data.cloudflare_access_application.by_name.aud
}

output "access_application_by_domain_id" {
  value = data.cloudflare_zero_trust_access_application.by_domain.id
}
