# Variables (no defaults for account_id and zone_id per testing guide)
variable "cloudflare_account_id" {
  type = string
}

variable "cloudflare_zone_id" {
  type = string
}

variable "cloudflare_domain" {
  description = "Cloudflare domain for testing"
  type        = string
}

locals {
  name_prefix = "cftftest"
}



# Pattern 23: Already-renamed v4 resource (exercises UpgradeState path, not MoveState)
# When the v4 config already uses cloudflare_zero_trust_access_group (the newer v4 name),
# tf-migrate does NOT generate a moved {} block. During v5 apply, Terraform triggers
# UpgradeState (not MoveState) to migrate the v4 state. This is the exact scenario
# that fails in APIX-741 when any_valid_service_token is a boolean in state.
resource "cloudflare_zero_trust_access_group" "cftftest_upgrade_state_boolean" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} UpgradeState Boolean Group"

  include = [
    {
      any_valid_service_token = {}
    },
  ]
}

# Pattern 24: Already-renamed v4 resource with multiple selectors (UpgradeState path)
resource "cloudflare_zero_trust_access_group" "cftftest_upgrade_state_mixed" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} UpgradeState Mixed Group"


  include = [
    {
      email = {
        email = "admin@example.com"
      }
    },
    {
      everyone = {}
    },
  ]
  exclude = [
    {
      certificate = {}
    },
  ]
}

# Pattern 1: Simple email selector
resource "cloudflare_zero_trust_access_group" "simple_email" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Simple Email Group"

  include = [
    {
      email = {
        email = "user1@example.com"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.simple_email
  to   = cloudflare_zero_trust_access_group.simple_email
}

# Pattern 2: Multiple selector types
resource "cloudflare_zero_trust_access_group" "multiple_selectors" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Multiple Selectors Group"

  include = [
    {
      email = {
        email = "admin@example.com"
      }
    },
    {
      email = {
        email = "manager@example.com"
      }
    },
    {
      ip = {
        ip = "192.168.1.0/24"
      }
    },
    {
      ip = {
        ip = "10.0.0.0/8"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.multiple_selectors
  to   = cloudflare_zero_trust_access_group.multiple_selectors
}

# Pattern 3: for_each with map
resource "cloudflare_zero_trust_access_group" "foreach_map" {
  for_each = {
    team1 = "Engineering Team"
    team2 = "Product Team"
    team3 = "Design Team"
  }

  account_id = var.cloudflare_account_id
  name       = format("%s %s", local.name_prefix, each.value)

  include = [
    {
      email_domain = {
        domain = "example.com"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.foreach_map
  to   = cloudflare_zero_trust_access_group.foreach_map
}

# Pattern 4: for_each with set
resource "cloudflare_zero_trust_access_group" "foreach_set" {
  for_each = toset(["contractors", "vendors", "partners"])

  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix}-${each.value}-group"

  include = [
    {
      ip = {
        ip = "192.0.2.1/32"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.foreach_set
  to   = cloudflare_zero_trust_access_group.foreach_set
}

# Pattern 5: count-based resources
resource "cloudflare_zero_trust_access_group" "count_based" {
  count = 3

  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Count Group ${count.index}"

  include = [
    {
      ip = {
        ip = "10.${count.index}.0.0/16"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.count_based
  to   = cloudflare_zero_trust_access_group.count_based
}

# Pattern 6: Conditional resource
resource "cloudflare_zero_trust_access_group" "conditional" {
  count = var.cloudflare_account_id != "" ? 1 : 0

  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Conditional Group"

  include = [
    {
      everyone = {}
    },
  ]
}

moved {
  from = cloudflare_access_group.conditional
  to   = cloudflare_zero_trust_access_group.conditional
}

# Pattern 7: Boolean selectors
resource "cloudflare_zero_trust_access_group" "booleans" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Boolean Selectors Group"


  include = [
    {
      everyone = {}
    },
  ]
  exclude = [
    {
      certificate = {}
    },
  ]
}

moved {
  from = cloudflare_access_group.booleans
  to   = cloudflare_zero_trust_access_group.booleans
}

# Pattern 8: Email domain selector
resource "cloudflare_zero_trust_access_group" "email_domains" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Email Domain Group"

  include = [
    {
      email_domain = {
        domain = "company.com"
      }
    },
    {
      email_domain = {
        domain = "partner.com"
      }
    },
    {
      email_domain = {
        domain = "vendor.com"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.email_domains
  to   = cloudflare_zero_trust_access_group.email_domains
}

# Pattern 9: Geo selector
resource "cloudflare_zero_trust_access_group" "geo" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Geo Group"

  include = [
    {
      geo = {
        country_code = "US"
      }
    },
    {
      geo = {
        country_code = "CA"
      }
    },
    {
      geo = {
        country_code = "GB"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.geo
  to   = cloudflare_zero_trust_access_group.geo
}

# Pattern 10: All three rule types
resource "cloudflare_zero_trust_access_group" "all_rules" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} All Rules Group"



  include = [
    {
      email = {
        email = "user@example.com"
      }
    },
  ]
  exclude = [
    {
      ip = {
        ip = "192.168.0.0/16"
      }
    },
  ]
  require = [
    {
      email_domain = {
        domain = "example.com"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.all_rules
  to   = cloudflare_zero_trust_access_group.all_rules
}

# Pattern 11: Multiple selectors in each rule
resource "cloudflare_zero_trust_access_group" "complex" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Complex Group"


  include = [
    {
      email = {
        email = "admin@example.com"
      }
    },
    {
      email = {
        email = "manager@example.com"
      }
    },
    {
      email_domain = {
        domain = "example.com"
      }
    },
    {
      ip = {
        ip = "10.0.0.0/8"
      }
    },
  ]
  exclude = [
    {
      ip = {
        ip = "10.0.1.0/24"
      }
    },
    {
      geo = {
        country_code = "CN"
      }
    },
    {
      geo = {
        country_code = "RU"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.complex
  to   = cloudflare_zero_trust_access_group.complex
}

# Pattern 12: Service token selector
resource "cloudflare_zero_trust_access_group" "service_tokens" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Service Token Group"

  include = [
    {
      any_valid_service_token = {}
    },
  ]
}

moved {
  from = cloudflare_access_group.service_tokens
  to   = cloudflare_zero_trust_access_group.service_tokens
}

# Pattern 13: Group and email list selectors
resource "cloudflare_zero_trust_access_group" "lists" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Lists Group"

  include = [
    {
      ip = {
        ip = "192.0.2.10/32"
      }
    },
    {
      ip = {
        ip = "192.0.2.11/32"
      }
    },
    {
      ip = {
        ip = "198.51.100.1/32"
      }
    },
    {
      email_list = {
        id = "list-id-1"
      }
    },
    {
      ip_list = {
        id = "iplist-id-1"
      }
    },
    {
      ip_list = {
        id = "iplist-id-2"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.lists
  to   = cloudflare_zero_trust_access_group.lists
}

# Pattern 14: Login method and device posture
resource "cloudflare_zero_trust_access_group" "auth_methods" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Auth Methods Group"

  include = [
    {
      login_method = {
        id = "method-id-1"
      }
    },
    {
      login_method = {
        id = "method-id-2"
      }
    },
    {
      device_posture = {
        integration_uid = "posture-id-1"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.auth_methods
  to   = cloudflare_zero_trust_access_group.auth_methods
}

# Pattern 15: Common name selector
resource "cloudflare_zero_trust_access_group" "common_name" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Common Name Group"

  include = [
    {
      common_name = {
        common_name = "client.example.com"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.common_name
  to   = cloudflare_zero_trust_access_group.common_name
}

# Pattern 15b: common_names overflow array selector
resource "cloudflare_zero_trust_access_group" "common_names" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Common Names Group"

  include = [
    {
      common_name = {
        common_name = "client1.example.com"
      }
    },
    {
      common_name = {
        common_name = "client2.example.com"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.common_names
  to   = cloudflare_zero_trust_access_group.common_names
}

# Pattern 16: Auth method selector
resource "cloudflare_zero_trust_access_group" "auth_method_selector" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Auth Method Selector Group"

  include = [
    {
      auth_method = {
        auth_method = "email"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.auth_method_selector
  to   = cloudflare_zero_trust_access_group.auth_method_selector
}

# Pattern 17: Lifecycle meta-arguments
resource "cloudflare_zero_trust_access_group" "lifecycle_test" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Lifecycle Test Group"


  lifecycle {
    create_before_destroy = true
  }
  include = [
    {
      email = {
        email = "lifecycle@example.com"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.lifecycle_test
  to   = cloudflare_zero_trust_access_group.lifecycle_test
}

# Pattern 18: Terraform functions
resource "cloudflare_zero_trust_access_group" "functions" {
  account_id = var.cloudflare_account_id
  name       = join("-", [local.name_prefix, "Function", "Test", "Group"])

  include = [for i in range(2) : {
    email = {
      email = "user${i}@example.com"
    }
  }]
}

moved {
  from = cloudflare_access_group.functions
  to   = cloudflare_zero_trust_access_group.functions
}

# Pattern 20: Cross-resource references
resource "cloudflare_zero_trust_access_group" "parent" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Parent Group"

  include = [
    {
      email = {
        email = "parent@example.com"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.parent
  to   = cloudflare_zero_trust_access_group.parent
}

resource "cloudflare_zero_trust_access_group" "child" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Child Group - References ${cloudflare_zero_trust_access_group.parent.name}"


  depends_on = [cloudflare_zero_trust_access_group.parent]
  include = [
    {
      email = {
        email = "child@example.com"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.child
  to   = cloudflare_zero_trust_access_group.child
}

# Pattern 21: external_evaluation selector
resource "cloudflare_zero_trust_access_group" "external_eval" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} External Evaluation Group"

  include = [
    {
      external_evaluation = {
        evaluate_url = "https://example.com/evaluate"
        keys_url     = "https://example.com/keys"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.external_eval
  to   = cloudflare_zero_trust_access_group.external_eval
}

# Pattern 22: auth_context selector
resource "cloudflare_zero_trust_access_group" "auth_context" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Auth Context Group"


  include = [
    {
      everyone = {}
    },
  ]
  require = [
    {
      auth_context = {
        id                   = "ctx-id-1"
        ac_id                = "ac-id-1"
        identity_provider_id = "idp-id-1"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.auth_context
  to   = cloudflare_zero_trust_access_group.auth_context
}

# Pattern 25: Azure block with list id (APIX-1110)
resource "cloudflare_zero_trust_access_group" "azure_list_id" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Azure List ID Group"

  include = [
    {
      azure_ad = {
        identity_provider_id = "idp-123"
        id                   = "group-id-1"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.azure_list_id
  to   = cloudflare_zero_trust_access_group.azure_list_id
}

# Pattern 26: GSuite block with list email
resource "cloudflare_zero_trust_access_group" "gsuite_list_email" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} GSuite List Email Group"

  include = [
    {
      gsuite = {
        email                = "group@example.com"
        identity_provider_id = "idp-123"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.gsuite_list_email
  to   = cloudflare_zero_trust_access_group.gsuite_list_email
}

# Pattern 27: Okta block with list name
resource "cloudflare_zero_trust_access_group" "okta_list_name" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Okta List Name Group"

  include = [
    {
      okta = {
        name                 = "okta-group-1"
        identity_provider_id = "idp-123"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.okta_list_name
  to   = cloudflare_zero_trust_access_group.okta_list_name
}

# Pattern 28: Filtered for expressions keep both iterator variables and the if clause
resource "cloudflare_zero_trust_access_group" "cftftest_filtered_for" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Filtered For Group"



  include = [for email, expires in { "user3@example.com" = "2099-01-01T00:00:00Z" } : {
    email = {
      email = email
    }
  } if timecmp(expires, plantimestamp()) > 0]
  exclude = [for i in ["10.0.0.1", "10.0.0.2"] : {
    ip = {
      ip = i
    }
  } if i != "10.0.0.1"]
  require = [for e in ["user4@example.com", ""] : {
    email = {
      email = e
    }
  } if e != ""]
}

moved {
  from = cloudflare_access_group.cftftest_filtered_for
  to   = cloudflare_zero_trust_access_group.cftftest_filtered_for
}

# Pattern 29: A filtered for expression inside a string keeps its if clause
resource "cloudflare_zero_trust_access_group" "cftftest_filtered_for_in_string" {
  account_id = var.cloudflare_account_id
  name       = "${local.name_prefix} Filtered For In String Group"

  include = [
    {
      email = {
        email = "${join(".", [for i, p in ["user5", ""] : p if p != ""])}@example.com"
      }
    },
  ]
}

moved {
  from = cloudflare_access_group.cftftest_filtered_for_in_string
  to   = cloudflare_zero_trust_access_group.cftftest_filtered_for_in_string
}
