package e2e

import (
	"errors"
	"reflect"
	"testing"
)

const certPackState = `{
  "resources": [
    {"module": "module.certificate_pack", "mode": "managed", "type": "cloudflare_certificate_pack", "name": "by_config",
     "instances": [
       {"index_key": "google-90d", "attributes": {"id": "p1", "zone_id": "z"}},
       {"index_key": "lets-encrypt-90d", "attributes": {"id": "p2", "zone_id": "z"}}
     ]},
    {"module": "module.certificate_pack", "mode": "managed", "type": "cloudflare_certificate_pack", "name": "count_based",
     "instances": [{"index_key": 0, "attributes": {"id": "p3", "zone_id": "z"}}]},
    {"mode": "managed", "type": "cloudflare_certificate_pack", "name": "with_branding",
     "instances": [{"attributes": {"id": "p4", "zone_id": "z"}}]},
    {"mode": "managed", "type": "cloudflare_record", "name": "r",
     "instances": [{"attributes": {"id": "p5", "zone_id": "z"}}]},
    {"mode": "data", "type": "cloudflare_certificate_pack", "name": "d",
     "instances": [{"attributes": {"id": "p6", "zone_id": "z"}}]}
  ]
}`

func TestFindCertificatePacks(t *testing.T) {
	got, err := findCertificatePacks(certPackState)
	if err != nil {
		t.Fatal(err)
	}
	want := []certificatePackEntry{
		{`module.certificate_pack.cloudflare_certificate_pack.by_config["google-90d"]`, "z", "p1"},
		{`module.certificate_pack.cloudflare_certificate_pack.by_config["lets-encrypt-90d"]`, "z", "p2"},
		{`module.certificate_pack.cloudflare_certificate_pack.count_based[0]`, "z", "p3"},
		{`cloudflare_certificate_pack.with_branding`, "z", "p4"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDeletedCertificatePacks(t *testing.T) {
	packs, _ := findCertificatePacks(certPackState)
	status := map[string]string{"p1": "deleted", "p2": "active", "p3": "validation_timed_out", "p4": "deleted"}
	got := deletedCertificatePacks(packs, func(_, id string) (string, error) {
		if id == "p4" {
			return "", errors.New("HTTP 500")
		}
		return status[id], nil
	})
	// p4 is deleted but its lookup failed, so it is kept.
	want := []string{`module.certificate_pack.cloudflare_certificate_pack.by_config["google-90d"]`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
