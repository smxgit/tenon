package project

import "testing"

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{
		"25MB": 25_000_000, "25 MiB": 25 << 20, "1024": 1024, "1.5GB": 1_500_000_000, "3KiB": 3072, "7 B": 7, "2kb": 2000,
	} {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "MB", "-1MB", "10XB", "1e3", "NaN MB", "99999999999GB"} {
		if n, err := ParseSize(in); err == nil {
			t.Errorf("ParseSize(%q) = %d, want an error", in, n)
		}
	}
}

func TestFormatSize(t *testing.T) {
	for n, want := range map[int64]string{12_345_678: "12.3 MB", 999: "999 B", 1000: "1.0 KB", 2_500_000_000: "2.5 GB"} {
		if got := FormatSize(n); got != want {
			t.Errorf("FormatSize(%d) = %q, want %q", n, got, want)
		}
	}
}

func FuzzParseSize(f *testing.F) {
	for _, s := range []string{"25MB", "1.5 GiB", "12", "-3", "9e99GB"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if n, err := ParseSize(s); err == nil && n < 0 {
			t.Fatalf("ParseSize(%q) = %d", s, n)
		}
	})
}
