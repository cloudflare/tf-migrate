package pages_project

import (
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"
)

func TestConvertEnvVars(t *testing.T) {
	for _, tt := range []struct{ name, input, want string }{
		{
			name:  "neither attribute",
			input: "fail_open = false\n",
			want:  "",
		},
		{
			name:  "variable maps are converted at plan time, secrets last",
			input: "environment_variables = var.envs\nsecrets = var.secs\n",
			want: `merge(var.envs == null ? {} : { for k, v in var.envs : k => { type = "plain_text", value = v } }, ` +
				`var.secs == null ? {} : { for k, v in var.secs : k => { type = "secret_text", value = v } })`,
		},
		{
			name:  "non-simple expression is parenthesized",
			input: "environment_variables = var.on ? var.envs : {}\n",
			want:  `(var.on ? var.envs : {}) == null ? {} : { for k, v in (var.on ? var.envs : {}) : k => { type = "plain_text", value = v } }`,
		},
		{
			name:  "literal and variable are merged",
			input: "environment_variables = { A = \"1\" }\nsecrets = var.secs\n",
			want: "merge({\nA = { type = \"plain_text\", value = \"1\" }\n}, " +
				`var.secs == null ? {} : { for k, v in var.secs : k => { type = "secret_text", value = v } })`,
		},
		{
			name:  "quoted and bare keys with the same name collapse to the secret",
			input: "environment_variables = { \"K\" = \"plain\" }\nsecrets = { K = \"secret\" }\n",
			want:  "{\nK = { type = \"secret_text\", value = \"secret\" }\n}",
		},
		{
			name:  "null values are dropped",
			input: "environment_variables = { A = null, B = \"2\" }\n",
			want:  "{\nB = { type = \"plain_text\", value = \"2\" }\n}",
		},
		{
			name:  "empty and null maps leave env_vars unset",
			input: "environment_variables = {}\nsecrets = null\n",
			want:  "",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, diags := hclwrite.ParseConfig([]byte(tt.input), "test.tf", hcl.InitialPos)
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			body := f.Body()
			if err := convertEnvVars(body); err != nil {
				t.Fatal(err)
			}
			for _, gone := range []string{"environment_variables", "secrets"} {
				if body.GetAttribute(gone) != nil {
					t.Errorf("%s still present", gone)
				}
			}
			got := ""
			if attr := body.GetAttribute("env_vars"); attr != nil {
				got = string(hclwrite.Format(attr.Expr().BuildTokens(nil).Bytes()))
			}
			if want := string(hclwrite.Format([]byte(tt.want))); got != want {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}
