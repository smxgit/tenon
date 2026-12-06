// Command gen writes internal/catalog/catalog_gen.go from the code of the
// repository. Run it from the repository root:
//
//	go run ./internal/catalog/gen
package main

import (
	"fmt"
	"os"

	"github.com/smxgit/tenon/internal/catalog"
)

func main() {
	src, err := catalog.Generate(".")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile("internal/catalog/catalog_gen.go", src, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
