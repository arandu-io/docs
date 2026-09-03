// Command check-claims refuses documentation that names a command the CLI no
// longer has.
package main

import (
	"os"

	"github.com/arandu-io/docs/internal/claimcheck"
)

func main() {
	os.Exit(claimcheck.Run(".", os.Args[1:], os.Stdout, os.Stderr))
}
