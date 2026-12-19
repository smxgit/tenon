// #region test
package tests

import "testing"

func TestEuros(t *testing.T) {
	for _, tc := range []struct {
		cents int
		want  string
	}{
		{450, "4.50 €"},
		{5, "0.05 €"},
		{0, "0.00 €"},
		{-120, "-1.20 €"},
	} {
		if got := Euros(tc.cents); got != tc.want {
			t.Errorf("Euros(%d) = %q, want %q", tc.cents, got, tc.want)
		}
	}
}

// #endregion test
