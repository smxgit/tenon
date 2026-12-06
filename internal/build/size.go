package build

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/smxgit/tenon/internal/project"
)

// PackageSize is the size a package adds to a binary: its code and data.
type PackageSize struct {
	Package string
	Size    int64
}

// runtimeData groups symbols that belong to no package: type descriptors,
// interface tables, constants.
const runtimeData = "(runtime data)"

// SizeReport builds the project for t with its symbols, in a temporary
// directory, and returns the size of each package, largest first.
func SizeReport(ctx context.Context, p *project.Project, t project.Target) ([]PackageSize, error) {
	dir, err := os.MkdirTemp("", "tenon-size-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	bin := filepath.Join(dir, FileName(p.Name, t))
	if err := run(ctx, p, t, bin, false); err != nil {
		return nil, err
	}
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, "go", "tool", "nm", "-size", bin)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, &CommandError{Output: errb.Bytes()}
		}
		return nil, err
	}
	sizes := map[string]int64{}
	sc := bufio.NewScanner(&out)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		// address size type name; undefined symbols have no address.
		f := strings.Fields(sc.Text())
		if len(f) < 4 || f[2] == "U" {
			continue
		}
		n, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil || n <= 0 {
			continue
		}
		sizes[packageOf(strings.Join(f[3:], " "))] += n
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	rep := make([]PackageSize, 0, len(sizes))
	for pkg, n := range sizes {
		rep = append(rep, PackageSize{pkg, n})
	}
	slices.SortFunc(rep, func(a, b PackageSize) int {
		return cmp.Or(cmp.Compare(b.Size, a.Size), cmp.Compare(a.Package, b.Package))
	})
	return rep, nil
}

// packageOf is the package of a symbol: the import path up to the first
// dot after its last slash, type arguments left out.
func packageOf(sym string) string {
	if strings.HasPrefix(sym, "type:") || strings.HasPrefix(sym, "go:") ||
		strings.HasPrefix(sym, "go.") || strings.HasPrefix(sym, "$") {
		return runtimeData
	}
	if i := strings.IndexByte(sym, '['); i >= 0 {
		sym = sym[:i]
	}
	slash := strings.LastIndexByte(sym, '/') + 1
	if dot := strings.IndexByte(sym[slash:], '.'); dot >= 0 {
		return sym[:slash+dot]
	}
	return runtimeData
}
