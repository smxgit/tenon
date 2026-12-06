//go:build !tenondev

package tenon

import "testing"

func TestNoDevAPIWithoutTag(t *testing.T) {
	c, base := startMgmt(t, "unix", helloWire)
	if code, _ := fetch(t, c, "GET", base+"/_tenon/api/routes"); code != 404 {
		t.Errorf("routes = %d, want 404 without the tenondev tag", code)
	}
}
