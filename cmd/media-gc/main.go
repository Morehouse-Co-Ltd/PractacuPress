// Command media-gc runs the media garbage collector as a standalone binary.
//
// The implementation lives in internal/operator/mediagc, so this binary and
// `practacu-press media-gc` execute exactly the same code.
package main

import (
	"fmt"
	"os"

	"github.com/practacu/practacu-press/internal/operator/mediagc"
)

func main() {
	if err := mediagc.Run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "media-gc failed: %v\n", err)
		os.Exit(1)
	}
}
