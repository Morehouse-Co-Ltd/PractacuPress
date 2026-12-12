// Command backup runs the backup maintenance command as a standalone binary.
//
// The implementation lives in internal/operator/backup, so this binary and
// `practacu-press backup` execute exactly the same code.
package main

import (
	"fmt"
	"os"

	"github.com/practacu/practacu-press/internal/operator/backup"
)

func main() {
	if err := backup.Run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "backup failed: %v\n", err)
		os.Exit(1)
	}
}
