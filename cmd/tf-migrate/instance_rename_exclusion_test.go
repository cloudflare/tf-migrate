package main

import (
	"testing"

	"github.com/cloudflare/tf-migrate/internal/transform"
)

// A per-hostname cloudflare_authenticated_origin_pulls keeps its v4 type, so
// its references must survive the type-wide rename to _settings.
func TestTypeRenameSkipsInstanceRenamedNames(t *testing.T) {
	const aop = "cloudflare_authenticated_origin_pulls"
	renames := []transform.InstanceRename{
		{OldType: aop, NewType: aop, Name: "host", Dir: "/cfg"},
		{OldType: aop, NewType: aop, Name: "zone", Dir: "/cfg/modules/x"},
	}
	removed := map[string]struct{}{"gone": {}}

	excluded := withInstanceRenameNames(removed, renames, aop, "/cfg")
	input := aop + ".host.id " + aop + ".zone.id " + aop + ".gone.id"
	got := replaceResourceTypeRefsSkippingMovedBlocks(input, aop, aop+"_settings", excluded)

	want := aop + ".host.id " + aop + "_settings.zone.id " + aop + ".gone.id"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if _, ok := removed["host"]; ok {
		t.Error("withInstanceRenameNames mutated the removed-refs map")
	}
	if _, ok := withInstanceRenameNames(removed, renames, "cloudflare_other", "/cfg")["host"]; ok {
		t.Error("names from another type were excluded")
	}
}
