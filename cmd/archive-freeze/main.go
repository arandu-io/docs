// Command archive-freeze refuses a change to the archived record.
package main

import (
	"os"

	"github.com/arandu-io/docs/internal/archivefreeze"
)

func main() {
	os.Exit(archivefreeze.Run(".", os.Args[1:], os.Stdout, os.Stderr))
}
