// Command searchindex runs the search index report/rebuild as a standalone binary.
//
// The implementation lives in internal/operator/searchindex, so this binary and
// `practacu-press searchindex` execute exactly the same code.
package main

import (
	"fmt"
	"os"

	"github.com/practacu/practacu-press/internal/operator/searchindex"
)

func main() {
	if err := searchindex.Run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "searchindex failed: %v\n", err)
		os.Exit(1)
	}
}
