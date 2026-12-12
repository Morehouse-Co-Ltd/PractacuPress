// Command migrate runs the additive schema migration as a standalone binary.
//
// The implementation lives in internal/operator/migrate, so this binary and
// `practacu-press migrate` execute exactly the same code.
package main

import (
	"fmt"
	"os"

	"github.com/practacu/practacu-press/internal/operator/migrate"
)

func main() {
	if err := migrate.Run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "migrate failed: %v\n", err)
		os.Exit(1)
	}
}
