package configfiles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGlob(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"b.tf", "a.tofu", "a.tf", "a.tofu.json", "a.tf.backup", "terraform.tfvars"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Glob(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range got {
		names = append(names, filepath.Base(p))
	}
	if want := "a.tf a.tofu b.tf"; strings.Join(names, " ") != want {
		t.Errorf("want %q, got %q", want, strings.Join(names, " "))
	}
}

func TestLoadedBy(t *testing.T) {
	got := LoadedBy([]string{"d/a.tofu", "d/a.tf", "d/b.tf", "d/c.tofu", "e/c.tf"})
	want := map[string]CLI{
		"d/a.tf":   Terraform,
		"d/a.tofu": OpenTofu,
		"d/b.tf":   Terraform | OpenTofu,
		"d/c.tofu": OpenTofu,
		"e/c.tf":   Terraform | OpenTofu, // another directory
	}
	for p, w := range want {
		if got[p] != w {
			t.Errorf("%s: want %b, got %b", p, w, got[p])
		}
		if paired := strings.HasPrefix(p, "d/a."); Paired(got, p) != paired {
			t.Errorf("%s: want paired %v", p, paired)
		}
	}
}
