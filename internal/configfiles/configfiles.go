// Package configfiles identifies the Terraform and OpenTofu configuration
// files tf-migrate reads and rewrites.
package configfiles

import (
	"path/filepath"
	"sort"
	"strings"
)

// Extensions are the native-syntax configuration file extensions. OpenTofu
// reads .tofu as well as .tf, and when foo.tf and foo.tofu sit in the same
// directory it loads only foo.tofu
// (https://opentofu.org/docs/language/files/). Terraform ignores .tofu, so a
// module can ship both, and tf-migrate migrates both.
var Extensions = []string{".tf", ".tofu"}

// IsConfigFile reports whether name is a native-syntax Terraform or OpenTofu
// configuration file.
func IsConfigFile(name string) bool {
	for _, ext := range Extensions {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

// Glob returns the configuration files directly in dir, sorted.
func Glob(dir string) ([]string, error) {
	var paths []string
	for _, ext := range Extensions {
		matches, err := filepath.Glob(filepath.Join(dir, "*"+ext))
		if err != nil {
			return nil, err
		}
		paths = append(paths, matches...)
	}
	sort.Strings(paths)
	return paths, nil
}

// CLI is a set of the CLIs that load a configuration file.
type CLI uint8

const (
	Terraform CLI = 1 << iota
	OpenTofu
)

// LoadedBy returns which CLIs load each of paths. OpenTofu loads every .tofu
// file, and every .tf file without a .tofu file of the same name next to it;
// Terraform loads only .tf files. Two files that no CLI loads together (their
// sets don't overlap) can declare the same block without it being a duplicate.
func LoadedBy(paths []string) map[string]CLI {
	out := make(map[string]CLI, len(paths))
	for _, p := range paths {
		if strings.HasSuffix(p, ".tofu") {
			out[p] = OpenTofu
		} else {
			out[p] = Terraform | OpenTofu
		}
	}
	for _, p := range paths {
		if stem, ok := strings.CutSuffix(p, ".tofu"); ok {
			if _, ok := out[stem+".tf"]; ok {
				out[stem+".tf"] = Terraform
			}
		}
	}
	return out
}

// Paired reports whether path, a key of loadedBy, is one of a foo.tf and
// foo.tofu pair.
func Paired(loadedBy map[string]CLI, path string) bool {
	stem := strings.TrimSuffix(path, filepath.Ext(path))
	_, tf := loadedBy[stem+".tf"]
	_, tofu := loadedBy[stem+".tofu"]
	return tf && tofu
}
