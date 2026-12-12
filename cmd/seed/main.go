// Command seed runs the default-site seed as a standalone binary.
//
// The implementation lives in internal/operator/seed, so this binary and
// `practacu-press seed` execute exactly the same code.
package main

import (
	"fmt"
	"os"

	"github.com/practacu/practacu-press/internal/operator/seed"
)

func main() {
	if err := seed.Run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "seed failed: %v\n", err)
		os.Exit(1)
	}
}
