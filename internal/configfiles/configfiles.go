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
