package project

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// units are the size suffixes: KB, MB and GB count in powers of 1000,
// KiB, MiB and GiB in powers of 1024.
var units = []struct {
	suffix string
	factor float64
}{
	{"kib", 1 << 10}, {"mib", 1 << 20}, {"gib", 1 << 30},
	{"kb", 1e3}, {"mb", 1e6}, {"gb", 1e9}, {"b", 1},
}

// ParseSize reads a size such as 25MB, 1.5 GiB or 1024 (bytes).
func ParseSize(s string) (int64, error) {
	num, factor := strings.TrimSpace(s), 1.0
	for _, u := range units {
		// Compared byte for byte: lowering the whole string could change
		// its length when it is not valid UTF-8.
		if n := len(num) - len(u.suffix); n >= 0 && strings.EqualFold(num[n:], u.suffix) {
			num, factor = strings.TrimSpace(num[:n]), u.factor
			break
		}
	}
	bad := fmt.Errorf("size %q: want a number and a unit, such as 25MB or 1.5GiB", s)
	if num == "" || strings.ContainsAny(num, "eE+-_xXpP") {
		return 0, bad
	}
	f, err := strconv.ParseFloat(num, 64)
	if err != nil || math.IsNaN(f) || f < 0 {
		return 0, bad
	}
	n := f * factor
	if n >= math.MaxInt64/2 {
		return 0, errors.New("size " + strconv.Quote(s) + " is too large")
	}
	return int64(n), nil
}

// FormatSize writes a size in bytes with a 1000-based unit: 999 B, 12.3 MB.
func FormatSize(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.1f KB", float64(n)/1e3)
	}
	return fmt.Sprintf("%d B", n)
}
