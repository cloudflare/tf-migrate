package zero_trust_access_policy

import (
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/cloudflare/tf-migrate/internal/testhelpers"
	"github.com/cloudflare/tf-migrate/internal/transform"
)

func TestConfigTransformation_Simple(t *testing.T) {
	migrator := NewV4ToV5Migrator()

	tests := []testhelpers.ConfigTestCase{
		{
			Name: "basic policy with simple fields",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    everyone = true
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ everyone = {} }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "policy with deprecated fields removed (zone_id + account_id present, precedence), session_duration preserved",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id       = "account-123"
  zone_id          = "zone-456"
  precedence       = 1
  session_duration = "24h"
  name             = "Test Policy"
  decision         = "allow"

  include {
    everyone = true
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id       = "account-123"
  name             = "Test Policy"
  decision         = "allow"
  session_duration = "24h"

  include = [{ everyone = {} }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "policy with approval_group renamed",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    everyone = true
  }

  approval_group {
    approvals_needed = 2
    email_addresses  = ["admin@example.com"]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  approval_groups = [{
    approvals_needed = 2
    email_addresses  = ["admin@example.com"]
  }]
  include = [{ everyone = {} }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "policy with connection_rules converted to attribute syntax",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "SSH Policy"
  decision   = "allow"

  include {
    everyone = true
  }

  connection_rules {
    ssh {
      usernames         = ["admin", "deploy"]
      allow_email_alias = true
    }
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "SSH Policy"
  decision   = "allow"

  connection_rules = {
    ssh = {
      usernames         = ["admin", "deploy"]
      allow_email_alias = true
    }
  }
  include = [{ everyone = {} }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
	}

	testhelpers.RunConfigTransformTests(t, tests, migrator)
}

func TestConfigTransformation_ZoneIDOnlyEmitsWarning(t *testing.T) {
	migrator := NewV4ToV5Migrator()

	input := `
resource "cloudflare_access_policy" "zone_scoped" {
  zone_id  = var.zone_id
  name     = "Zone Scoped Policy"
  decision = "allow"

  include {
    everyone = true
  }
}`

	// Parse the input HCL
	file, diags := hclwrite.ParseConfig([]byte(input), "test.tf", hcl.InitialPos)
	if diags.HasErrors() {
		t.Fatalf("Failed to parse input HCL: %v", diags)
	}

	ctx := &transform.Context{
		Content:     []byte(input),
		Filename:    "test.tf",
		CFGFile:     file,
		Diagnostics: hcl.Diagnostics{},
	}

	// Get the resource block
	body := file.Body()
	var resourceBlock *hclwrite.Block
	for _, block := range body.Blocks() {
		if block.Type() == "resource" {
			resourceBlock = block
			break
		}
	}
	if resourceBlock == nil {
		t.Fatal("Resource block not found")
	}

	// Transform
	result, err := migrator.TransformConfig(ctx, resourceBlock)
	if err != nil {
		t.Fatalf("TransformConfig returned error: %v", err)
	}

	if result == nil {
		t.Fatal("Expected non-nil result")
	}

	// Should have a warning diagnostic about zone_id -> account_id
	if len(ctx.Diagnostics) != 1 {
		t.Fatalf("Expected 1 diagnostic, got %d", len(ctx.Diagnostics))
	}
	diag := ctx.Diagnostics[0]
	if diag.Severity != hcl.DiagWarning {
		t.Errorf("Expected DiagWarning severity, got %v", diag.Severity)
	}
	if !strings.Contains(diag.Summary, "zone_id removed") {
		t.Errorf("Expected summary to mention 'zone_id removed', got: %s", diag.Summary)
	}
	if !strings.Contains(diag.Summary, "account_id required") {
		t.Errorf("Expected summary to mention 'account_id required', got: %s", diag.Summary)
	}
	if !strings.Contains(diag.Detail, "zone_scoped") {
		t.Errorf("Expected detail to mention resource name 'zone_scoped', got: %s", diag.Detail)
	}

	// Verify zone_id was removed from the output
	outputBody := resourceBlock.Body()
	if outputBody.GetAttribute("zone_id") != nil {
		t.Error("Expected zone_id to be removed from output")
	}
	// Verify account_id was NOT added (user must add it manually)
	if outputBody.GetAttribute("account_id") != nil {
		t.Error("Expected account_id to NOT be auto-added (user must add manually)")
	}
}

func TestConfigTransformation_ZoneIDWithAccountIDNoWarning(t *testing.T) {
	migrator := NewV4ToV5Migrator()

	input := `
resource "cloudflare_access_policy" "both_ids" {
  account_id = "account-123"
  zone_id    = "zone-456"
  name       = "Both IDs Policy"
  decision   = "allow"

  include {
    everyone = true
  }
}`

	// Parse the input HCL
	file, diags := hclwrite.ParseConfig([]byte(input), "test.tf", hcl.InitialPos)
	if diags.HasErrors() {
		t.Fatalf("Failed to parse input HCL: %v", diags)
	}

	ctx := &transform.Context{
		Content:     []byte(input),
		Filename:    "test.tf",
		CFGFile:     file,
		Diagnostics: hcl.Diagnostics{},
	}

	// Get the resource block
	body := file.Body()
	var resourceBlock *hclwrite.Block
	for _, block := range body.Blocks() {
		if block.Type() == "resource" {
			resourceBlock = block
			break
		}
	}
	if resourceBlock == nil {
		t.Fatal("Resource block not found")
	}

	// Transform
	_, err := migrator.TransformConfig(ctx, resourceBlock)
	if err != nil {
		t.Fatalf("TransformConfig returned error: %v", err)
	}

	// Should have NO diagnostics when both account_id and zone_id are present
	if len(ctx.Diagnostics) != 0 {
		t.Errorf("Expected 0 diagnostics when account_id is present, got %d", len(ctx.Diagnostics))
	}

	// Verify zone_id was removed
	outputBody := resourceBlock.Body()
	if outputBody.GetAttribute("zone_id") != nil {
		t.Error("Expected zone_id to be removed from output")
	}
	// Verify account_id was preserved
	if outputBody.GetAttribute("account_id") == nil {
		t.Error("Expected account_id to be preserved")
	}
}

func TestConfigTransformation_Conditions(t *testing.T) {
	migrator := NewV4ToV5Migrator()

	tests := []testhelpers.ConfigTestCase{
		{
			Name: "boolean condition - everyone true",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    everyone = true
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ everyone = {} }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "boolean condition - any_valid_service_token true",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    any_valid_service_token = true
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ any_valid_service_token = {} }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "array expansion - email",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = ["alice@example.com", "bob@example.com"]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ email = { email = "alice@example.com" } },
  { email = { email = "bob@example.com" } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "array expansion - group",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    group = ["group-id-1", "group-id-2"]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ group = { id = "group-id-1" } },
  { group = { id = "group-id-2" } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "mixed conditions - boolean and array",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    everyone = true
    email    = ["admin@example.com"]
    group    = ["admins"]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ email = { email = "admin@example.com" } },
    { group = { id = "admins" } },
  { everyone = {} }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "github with teams expansion",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    github = [{
      name                 = "my-org"
      teams                = ["engineering", "devops"]
      identity_provider_id = "provider-123"
    }]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ github_organization = { name = "my-org"
    team = "engineering"
    identity_provider_id = "provider-123" } },
    { github_organization = { name = "my-org"
      team = "devops"
  identity_provider_id = "provider-123" } }]
}

moved {
  from = cloudflare_access_policy.test
			to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "array expansion - device_posture email_list ip_list",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    device_posture = ["posture-1"]
    email_list     = ["email-list-1"]
    ip_list        = ["ip-list-1"]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ device_posture = { integration_uid = "posture-1" } },
    { email_list = { id = "email-list-1" } },
  { ip_list = { id = "ip-list-1" } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "nested block expansion - azure okta gsuite",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    azure {
      id                   = ["group-1", "group-2"]
      identity_provider_id = "idp-1"
    }
    okta {
      name                 = ["okta-1", "okta-2"]
      identity_provider_id = "idp-2"
    }
    gsuite {
      email                = ["team@example.com"]
      identity_provider_id = "idp-3"
    }
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ azure_ad = { id = "group-1"
    identity_provider_id = "idp-1" } },
    { azure_ad = { id = "group-2"
      identity_provider_id = "idp-1" } },
    { okta = { name = "okta-1"
      identity_provider_id = "idp-2" } },
    { okta = { name = "okta-2"
      identity_provider_id = "idp-2" } },
  { gsuite = { email = "team@example.com"
  identity_provider_id = "idp-3" } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "nested block expansion - saml oidc external_evaluation auth_context",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    saml {
      attribute_name       = "group"
      attribute_value      = "eng"
      identity_provider_id = "idp-1"
    }
    oidc {
      claim_name           = "roles"
      claim_value          = "admin"
      identity_provider_id = "idp-2"
    }
    external_evaluation {
      evaluate_url = "https://example.com/evaluate"
      keys_url     = "https://example.com/keys"
    }
    auth_context {
      id                   = "ctx-id"
      ac_id                = "ctx-ac-id"
      identity_provider_id = "idp-3"
    }
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ saml = { attribute_name = "group"
    attribute_value = "eng"
    identity_provider_id = "idp-1" } },
    { oidc = { claim_name = "roles"
      claim_value = "admin"
      identity_provider_id = "idp-2" } },
    { external_evaluation = { evaluate_url = "https://example.com/evaluate"
      keys_url = "https://example.com/keys" } },
  { auth_context = { id = "ctx-id"
  ac_id = "ctx-ac-id"
  identity_provider_id = "idp-3" } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "exclude and require conditions",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = ["allowed@example.com"]
  }

  exclude {
    geo = ["CN", "RU"]
  }

  require {
    certificate = true
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ email = { email = "allowed@example.com"  }  }]
  exclude = [{ geo = { country_code = "CN"  }  },
  { geo = { country_code = "RU"  }  }]
  require = [{ certificate = {}  }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "ip and email_domain expansion",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    ip           = ["192.168.1.0/24", "10.0.0.0/8"]
    email_domain = ["example.com", "company.org"]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ ip = { ip = "192.168.1.0/24" } },
    { ip = { ip = "10.0.0.0/8" } },
    { email_domain = { domain = "example.com" } },
  { email_domain = { domain = "company.org" } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "common_name single string",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    common_name = "device1.example.com"
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ common_name = { common_name = "device1.example.com" } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "common_names overflow array",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    common_names = ["device1.example.com", "device2.example.com"]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ common_name = { common_name = "device1.example.com" } },
  { common_name = { common_name = "device2.example.com" } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "auth_method single string",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    auth_method = "swk"
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ auth_method = { auth_method = "swk" } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "login_method array",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    login_method = ["otp", "warp"]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ login_method = { id = "otp" } },
  { login_method = { id = "warp" } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
	}

	testhelpers.RunConfigTransformTests(t, tests, migrator)
}

func TestConfigTransformation_ApplicationScopedPolicySkipped(t *testing.T) {
	migrator := NewV4ToV5Migrator()

	input := `
resource "cloudflare_access_policy" "test" {
  account_id     = "account-123"
  application_id = "app-789"
  name           = "Test Policy"
  decision       = "allow"
  precedence     = 1

  include {
    everyone = true
  }
}`

	// Parse the input HCL
	file, diags := hclwrite.ParseConfig([]byte(input), "test.tf", hcl.InitialPos)
	if diags.HasErrors() {
		t.Fatalf("Failed to parse input HCL: %v", diags)
	}

	ctx := &transform.Context{
		Content:     []byte(input),
		Filename:    "test.tf",
		CFGFile:     file,
		Diagnostics: hcl.Diagnostics{},
	}

	// Get the resource block
	body := file.Body()
	var resourceBlock *hclwrite.Block
	for _, block := range body.Blocks() {
		if block.Type() == "resource" {
			resourceBlock = block
			break
		}
	}
	if resourceBlock == nil {
		t.Fatal("Resource block not found")
	}

	// Transform
	result, err := migrator.TransformConfig(ctx, resourceBlock)
	if err != nil {
		t.Fatalf("TransformConfig returned error: %v", err)
	}

	// Should return a removed block and RemoveOriginal should be true
	if result == nil {
		t.Fatal("Expected non-nil result")
	}
	if len(result.Blocks) != 1 {
		t.Errorf("Expected 1 block (removed block), got %d", len(result.Blocks))
	}
	if !result.RemoveOriginal {
		t.Error("Expected RemoveOriginal to be true")
	}

	// Block should be a "removed" block
	if result.Blocks[0].Type() != "removed" {
		t.Errorf("Expected block type 'removed', got '%s'", result.Blocks[0].Type())
	}

	// The removed block should have the correct "from" attribute
	removedBody := result.Blocks[0].Body()
	fromAttr := removedBody.GetAttribute("from")
	if fromAttr == nil {
		t.Error("Expected removed block to have 'from' attribute")
	} else {
		fromExpr := string(fromAttr.Expr().BuildTokens(nil).Bytes())
		if !strings.Contains(fromExpr, "cloudflare_access_policy.test") {
			t.Errorf("Expected 'from' to reference cloudflare_access_policy.test, got: %s", fromExpr)
		}
	}

	// Should have a warning diagnostic
	if len(ctx.Diagnostics) != 1 {
		t.Fatalf("Expected 1 diagnostic, got %d", len(ctx.Diagnostics))
	}
	if ctx.Diagnostics[0].Severity != hcl.DiagWarning {
		t.Errorf("Expected DiagWarning severity, got %v", ctx.Diagnostics[0].Severity)
	}
	if ctx.Diagnostics[0].Summary != "Application-scoped access policy must be inlined" {
		t.Errorf("Unexpected diagnostic summary: %s", ctx.Diagnostics[0].Summary)
	}
	if !strings.Contains(ctx.Diagnostics[0].Detail, "cloudflare_access_policy.test") {
		t.Errorf("Expected diagnostic detail to mention resource name, got: %s", ctx.Diagnostics[0].Detail)
	}
	if !strings.Contains(ctx.Diagnostics[0].Detail, "preserving all conditions and precedence") {
		t.Errorf("Expected diagnostic detail to explain manual conversion, got: %s", ctx.Diagnostics[0].Detail)
	}
	// Check that destructive warning is included
	if !strings.Contains(ctx.Diagnostics[0].Detail, "DESTRUCTIVE IF APPLIED WITHOUT CHANGES") {
		t.Errorf("Expected diagnostic detail to include destructive warning, got: %s", ctx.Diagnostics[0].Detail)
	}
	if !strings.Contains(ctx.Diagnostics[0].Detail, "complete original v4 policy") {
		t.Errorf("Expected diagnostic detail to locate the original policy, got: %s", ctx.Diagnostics[0].Detail)
	}

	// Verify the removed block contains warning comments
	removedOutput := string(hclwrite.Format(result.Blocks[0].BuildTokens(nil).Bytes()))
	if !strings.Contains(removedOutput, "MIGRATION WARNING") {
		t.Errorf("Expected removed block to contain MIGRATION WARNING comment, got: %s", removedOutput)
	}
	if !strings.Contains(removedOutput, "MUST add a policies") {
		t.Errorf("Expected removed block to contain policy warning, got: %s", removedOutput)
	}
}

// TestConfigTransformation_AlreadyV5Named tests the scenario from BUGS-2006:
// The user has already run tf-migrate once (or manually renamed resources),
// so the resource type is already "cloudflare_zero_trust_access_policy" (v5 name),
// but the nested include/exclude/require blocks are still in v4 block syntax.
// tf-migrate must still convert the blocks even when the resource name is already v5.
func TestConfigTransformation_AlreadyV5Named(t *testing.T) {
	migrator := NewV4ToV5Migrator()

	tests := []testhelpers.ConfigTestCase{
		{
			Name: "v5-named resource with include block still in block syntax",
			Input: `
resource "cloudflare_zero_trust_access_policy" "sarav2_testing_sara_token" {
  account_id = "account-123"
  name       = "Sara Token Policy"
  decision   = "allow"

  include {
    email = ["sara@example.com"]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "sarav2_testing_sara_token" {
  account_id = "account-123"
  name       = "Sara Token Policy"
  decision   = "allow"

  include = [{ email = { email = "sara@example.com" } }]
}`,
		},
		{
			Name: "v5-named resource with multiple condition blocks still in block syntax",
			Input: `
resource "cloudflare_zero_trust_access_policy" "assemblyline_valid_cloudflare_email" {
  account_id = "account-123"
  name       = "Assemblyline Policy"
  decision   = "allow"

  include {
    email_domain = ["cloudflare.com"]
  }

  require {
    certificate = true
  }

  exclude {
    geo = ["CN"]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "assemblyline_valid_cloudflare_email" {
  account_id = "account-123"
  name       = "Assemblyline Policy"
  decision   = "allow"

  include = [{ email_domain = { domain = "cloudflare.com" } }]
  require = [{ certificate = {} }]
  exclude = [{ geo = { country_code = "CN" } }]
}`,
		},
		{
			Name: "v5-named resource with everyone include block",
			Input: `
resource "cloudflare_zero_trust_access_policy" "test_everyone" {
  account_id = "account-123"
  name       = "Everyone Policy"
  decision   = "allow"

  include {
    everyone = true
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test_everyone" {
  account_id = "account-123"
  name       = "Everyone Policy"
  decision   = "allow"

  include = [{ everyone = {} }]
}`,
		},
	}

	testhelpers.RunConfigTransformTests(t, tests, migrator)
}

// TestConfigTransformation_VariableReferences covers issue #303.
func TestConfigTransformation_VariableReferences(t *testing.T) {
	migrator := NewV4ToV5Migrator()

	tests := []testhelpers.ConfigTestCase{
		{
			Name: "exclude with variable reference for geo (issue #303)",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email_domain = ["example.com"]
  }

  exclude {
    geo = local.blocked_countries
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ email_domain = { domain = "example.com" } }]
  exclude = [for v in local.blocked_countries : { geo = { country_code = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "exclude with mixed variable and literal (issue #303 full scenario)",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email_domain = ["example.com"]
  }

  exclude {
    geo   = local.blocked_countries
    email = [local.service_account]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ email_domain = { domain = "example.com" } }]
  exclude = concat([for v in local.blocked_countries : { geo = { country_code = v } }], [{ email = { email = local.service_account } }])
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "include with variable reference for group",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    group = var.allowed_groups
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in var.allowed_groups : { group = { id = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "require with variable reference for ip",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    everyone = true
  }

  require {
    ip = var.allowed_ips
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ everyone = {} }]
  require = [for v in var.allowed_ips : { ip = { ip = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "exclude with function call expression for geo",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    everyone = true
  }

  exclude {
    geo = tolist(var.blocked_countries)
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ everyone = {} }]
  exclude = [for v in tolist(var.blocked_countries) : { geo = { country_code = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "for expression with key variable and if clause keeps both",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [
      for email, expires in local.temporary_emails : email
      if timecmp(expires, plantimestamp()) > 0
    ]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for email, expires in local.temporary_emails : email if timecmp(expires, plantimestamp()) > 0] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "for expression with if clause alongside a static selector",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    everyone = true
  }

  require {
    email = [for e in var.emails : lower(e) if e != "" && !startswith(e, "test")]
    geo   = ["US"]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [{ everyone = {} }]
  require = concat([for v in [for e in var.emails : lower(e) if e != "" && !startswith(e, "test")] : { email = { email = v } }], [{ geo = { country_code = "US" } }])
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "for expression without if clause",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for e in var.emails : e]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for e in var.emails : e] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "splat in if clause is copied from source",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for u in var.users : u.email if !contains(var.blocked[*].email, u.email)]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for u in var.users : u.email if !contains(var.blocked[*].email, u.email)] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "splat compared in if clause is not replaced with null",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for u in var.users : u.email if u.email != var.admins[*].email[0]]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for u in var.users : u.email if u.email != var.admins[*].email[0]] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "legacy attribute splat in if clause is copied from source",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for u in var.users : u.email if !contains(var.blocked.*.email, u.email)]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for u in var.users : u.email if !contains(var.blocked.*.email, u.email)] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "splat as the whole selector value",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = var.users[*].email
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in var.users[*].email : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "null in if clause stays null",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for u in var.users : u.email if u.email != null]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for u in var.users : u.email if u.email != null] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "object for expression with grouping keeps arrow and ellipsis",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = keys({for u in var.users : u.team => u.email... if length(u.email) > 0})
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in keys({ for u in var.users : u.team => u.email... if length(u.email) > 0 }) : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "conditional in parentheses in if clause",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for u in var.users : u.email if (u.admin ? u.active : u.verified)]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for u in var.users : u.email if (u.admin ? u.active : u.verified)] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "unary negate in if clause",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for u in var.users : u.email if u.level > -var.min_level]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for u in var.users : u.email if u.level > -var.min_level] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "if clause keeps expanded function arguments",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for u in var.users : u.email if !contains(concat(var.blocked_lists...), u.email)]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for u in var.users : u.email if !contains(concat(var.blocked_lists...), u.email)] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "if clause keeps a numeric index on a function result",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for e in var.emails : e if split("@", e)[1] == "example.com"]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for e in var.emails : e if split("@", e)[1] == "example.com"] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "if clause keeps string escapes",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for e in var.emails : e if can(regex("@example\\.com$", e))]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for e in var.emails : e if can(regex("@example\\.com$", e))] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "if clause keeps a bare IP",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    ip = [for i in var.office_ips : i if i != "10.0.0.1"]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for i in var.office_ips : i if i != "10.0.0.1"] : { ip = { ip = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "literal IPs stay comparable to the if clause",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    ip = [for i in ["10.0.0.1", "10.0.0.2"] : i if i != "10.0.0.1"]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for i in ["10.0.0.1", "10.0.0.2"] : i if i != "10.0.0.1"] : { ip = { ip = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "if clause can span lines",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for u in var.users : u.email if u.active &&
    !contains(concat(var.blocked_lists...), u.email)]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for u in var.users : u.email if u.active &&
    !contains(concat(var.blocked_lists...), u.email)] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "for value keeps a numeric index on a function result",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for e in var.emails : split(",", e)[1] if e != ""]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for e in var.emails : split(",", e)[1] if e != ""] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "for collection keeps expanded function arguments",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for e in concat(var.email_lists...) : e]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for e in concat(var.email_lists...) : e] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
		{
			Name: "for value keeps string escapes",
			Input: `
resource "cloudflare_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include {
    email = [for e in var.emails : replace(e, "/\\s+/", "")]
  }
}`,
			Expected: `
resource "cloudflare_zero_trust_access_policy" "test" {
  account_id = "account-123"
  name       = "Test Policy"
  decision   = "allow"

  include = [for v in [for e in var.emails : replace(e, "/\\s+/", "")] : { email = { email = v } }]
}

moved {
  from = cloudflare_access_policy.test
  to   = cloudflare_zero_trust_access_policy.test
}`,
		},
	}

	testhelpers.RunConfigTransformTests(t, tests, migrator)
}

// A node with no case in buildExprTokens and no source range can only come
// from the migrator itself; it must surface the marker, not a bare null.
func TestBuildExprTokens_UnknownSynthesizedNode(t *testing.T) {
	m := &V4ToV5Migrator{}
	got := string(m.buildExprTokens(&hclsyntax.SplatExpr{}, nil).Bytes())
	if !strings.Contains(got, unknownExprMarker) {
		t.Fatalf("expected %q in output, got %q", unknownExprMarker, got)
	}
}

// The bail-out only fires for a synthesized node type buildExprTokens has no
// case for, which parsed config can't produce, so drive it with one directly.
func TestSetConditionOrWarn_UnknownExprKeepsV4Value(t *testing.T) {
	m := &V4ToV5Migrator{}
	f, diags := hclwrite.ParseConfig([]byte("include = [{ everyone = true }]\n"), "test.tf", hcl.InitialPos)
	if diags.HasErrors() {
		t.Fatal(diags)
	}
	ctx := &transform.Context{}

	setConditionOrWarn(ctx, f.Body(), "test", "include", m.buildExprTokens(&hclsyntax.SplatExpr{}, nil))

	got := string(f.Bytes())
	if !strings.Contains(got, "include = [{ everyone = true }]") || strings.Contains(got, "null") {
		t.Errorf("expected v4 value kept and no null, got:\n%s", got)
	}
	if !strings.Contains(got, "# MIGRATION WARNING: include could not be converted automatically; rewrite it in v5 syntax") {
		t.Errorf("expected warning comment, got:\n%s", got)
	}
	if len(ctx.Diagnostics) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(ctx.Diagnostics))
	}
	d := ctx.Diagnostics[0]
	if d.Severity != hcl.DiagWarning || d.Summary != "MIGRATION WARNING: access policy condition needs manual migration" ||
		!strings.Contains(d.Detail, "cloudflare_zero_trust_access_policy.test") || !strings.Contains(d.Detail, "include") {
		t.Errorf("unexpected diagnostic: %+v", d)
	}
}
