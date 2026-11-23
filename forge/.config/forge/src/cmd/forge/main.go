// Command forge is the forge CLI. The launcher builds it and runs it. See the cli package.
package main

import (
	"os"

	"forge/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr))
}
