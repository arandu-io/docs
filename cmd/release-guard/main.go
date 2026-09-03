// Command release-guard refuses a tag that must not become a release.
package main

import (
	"os"

	"github.com/arandu-io/docs/internal/releaseguard"
)

func main() {
	os.Exit(releaseguard.Run(".", os.Args[1:], os.Stdout, os.Stderr))
}
