package htmx

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"

	"github.com/smxgit/tenon/internal/yaml"
)

// TestMatchesAssetsLock fails when htmx.min.js or Version drift from the
// entry recorded in assets.lock.
func TestMatchesAssetsLock(t *testing.T) {
	data, err := os.ReadFile("../../../assets.lock")
	if err != nil {
		t.Fatal(err)
	}
	root, err := yaml.Parse(data)
	if err != nil {
		t.Fatalf("assets.lock: %v", err)
	}
	entries := map[string]map[string]string{} // by file
	for _, p := range root.Pairs {
		if p.Key != "assets" {
			continue
		}
		for _, item := range p.Value.Items {
			fields := map[string]string{}
			for _, f := range item.Pairs {
				fields[f.Key] = f.Value.Value
			}
			entries[fields["file"]] = fields
		}
	}
	for file, data := range map[string][]byte{"internal/assets/htmx/htmx.min.js": Script, "internal/assets/htmx/hx-sse.min.js": SSE} {
		entry := entries[file]
		if entry == nil {
			t.Errorf("assets.lock has no entry for %s", file)
			continue
		}
		sum := sha256.Sum256(data)
		if got := hex.EncodeToString(sum[:]); got != entry["sha256"] {
			t.Errorf("%s sha256 = %s, assets.lock says %s", file, got, entry["sha256"])
		}
		if entry["name"] != "htmx.org" || entry["version"] != Version {
			t.Errorf("%s: assets.lock says %s %s, want htmx.org %s", file, entry["name"], entry["version"], Version)
		}
	}
}
