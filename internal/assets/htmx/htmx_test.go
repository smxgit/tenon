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
	var entry map[string]string
	for _, p := range root.Pairs {
		if p.Key != "assets" {
			continue
		}
		for _, item := range p.Value.Items {
			fields := map[string]string{}
			for _, f := range item.Pairs {
				fields[f.Key] = f.Value.Value
			}
			if fields["name"] == "htmx.org" {
				entry = fields
			}
		}
	}
	if entry == nil {
		t.Fatal("assets.lock has no htmx.org entry")
	}
	sum := sha256.Sum256(Script)
	if got := hex.EncodeToString(sum[:]); got != entry["sha256"] {
		t.Errorf("htmx.min.js sha256 = %s, assets.lock says %s", got, entry["sha256"])
	}
	if entry["version"] != Version {
		t.Errorf("Version = %s, assets.lock says %s", Version, entry["version"])
	}
	if entry["file"] != "internal/assets/htmx/htmx.min.js" {
		t.Errorf("assets.lock file = %s", entry["file"])
	}
}
