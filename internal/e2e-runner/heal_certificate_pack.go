package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// certificatePackStatusFunc returns the API status of a certificate pack,
// e.g. "active" or "deleted".
type certificatePackStatusFunc func(zoneID, packID string) (string, error)

// certificatePackEntry is one cloudflare_certificate_pack instance in state.
type certificatePackEntry struct {
	Address string
	ZoneID  string
	ID      string
}

// healDeletedCertificatePackState removes cloudflare_certificate_pack entries
// whose pack the API reports as deleted.
//
// v4's Read() only checks for status "deleted" when the GET fails, but the API
// returns deleted packs with a 200, so they stay in state. The API also adds a
// *.sni.cloudflaressl.com host, which forces a replacement on every plan, and
// destroying an already deleted pack fails with "Bad response certificate
// service (1406)". Removing the entry lets the plan create a new pack instead.
//
// Entries whose status can't be read are left alone.
func healDeletedCertificatePackState(v4TF *TerraformRunner, status certificatePackStatusFunc) (int, error) {
	stateJSON, err := v4TF.Run("state", "pull")
	if err != nil {
		return 0, fmt.Errorf("failed to pull state: %w", err)
	}
	packs, err := findCertificatePacks(stateJSON)
	if err != nil {
		return 0, err
	}

	deleted := deletedCertificatePacks(packs, status)
	if len(deleted) == 0 {
		return 0, nil
	}

	printYellow("Detected %d cloudflare_certificate_pack state entr%s whose pack is deleted (v4 Read() keeps them, and destroying them fails with 1406). Removing so they recreate cleanly...",
		len(deleted), pluralizeEntry(len(deleted)))
	for _, addr := range deleted {
		printYellow("  - %s", addr)
		if err := v4TF.StateRm(addr); err != nil {
			return 0, fmt.Errorf("failed to remove deleted certificate pack %s: %w", addr, err)
		}
	}
	printSuccess("Removed %d deleted certificate pack state entr%s", len(deleted), pluralizeEntry(len(deleted)))
	return len(deleted), nil
}

// deletedCertificatePacks returns the addresses of packs whose status is
// "deleted". Lookup errors are reported and the entry is kept.
func deletedCertificatePacks(packs []certificatePackEntry, status certificatePackStatusFunc) []string {
	var deleted []string
	for _, p := range packs {
		s, err := status(p.ZoneID, p.ID)
		if err != nil {
			printYellow("Warning: could not check certificate pack %s: %v", p.Address, err)
			continue
		}
		if s == "deleted" {
			deleted = append(deleted, p.Address)
		}
	}
	return deleted
}

// findCertificatePacks lists the cloudflare_certificate_pack instances in a
// pulled state.
func findCertificatePacks(stateJSON string) ([]certificatePackEntry, error) {
	var state struct {
		Resources []struct {
			Module    string `json:"module"`
			Mode      string `json:"mode"`
			Type      string `json:"type"`
			Name      string `json:"name"`
			Instances []struct {
				IndexKey   any            `json:"index_key"`
				Attributes map[string]any `json:"attributes"`
			} `json:"instances"`
		} `json:"resources"`
	}
	if err := json.Unmarshal([]byte(stateJSON), &state); err != nil {
		return nil, fmt.Errorf("failed to parse pulled state: %w", err)
	}

	var packs []certificatePackEntry
	for _, r := range state.Resources {
		if r.Mode != "managed" || r.Type != "cloudflare_certificate_pack" {
			continue
		}
		for _, inst := range r.Instances {
			zoneID, _ := inst.Attributes["zone_id"].(string)
			id, _ := inst.Attributes["id"].(string)
			if zoneID == "" || id == "" {
				continue
			}
			packs = append(packs, certificatePackEntry{
				Address: stateAddress(r.Module, r.Type, r.Name, inst.IndexKey),
				ZoneID:  zoneID,
				ID:      id,
			})
		}
	}
	return packs, nil
}

// stateAddress builds a resource instance address from pulled state fields.
func stateAddress(module, typ, name string, indexKey any) string {
	addr := typ + "." + name
	if module != "" {
		addr = module + "." + addr
	}
	switch k := indexKey.(type) {
	case string:
		addr = fmt.Sprintf("%s[%q]", addr, k)
	case float64:
		addr = fmt.Sprintf("%s[%d]", addr, int(k))
	}
	return addr
}

// apiCertificatePackStatus looks up certificate pack status with the
// Cloudflare API, using the e2e email and global API key.
func apiCertificatePackStatus(env *E2EEnv) certificatePackStatusFunc {
	client := &http.Client{Timeout: 15 * time.Second}
	return func(zoneID, packID string) (string, error) {
		url := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/ssl/certificate_packs/%s", zoneID, packID)
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("X-Auth-Email", env.Email)
		req.Header.Set("X-Auth-Key", env.APIKey)
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("GET certificate pack: HTTP %d", resp.StatusCode)
		}
		var body struct {
			Result struct {
				Status string `json:"status"`
			} `json:"result"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			return "", fmt.Errorf("decode certificate pack: %w", err)
		}
		return body.Result.Status, nil
	}
}
