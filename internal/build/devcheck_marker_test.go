//go:build tenondev

package build

import (
	"testing"

	"github.com/smxgit/tenon/internal/devmode"
)

func TestMarkerMatches(t *testing.T) {
	if string(marker()) != devmode.Marker {
		t.Errorf("marker %q, devmode.Marker %q", marker(), devmode.Marker)
	}
}
