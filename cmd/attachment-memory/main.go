// Command attachment-memory keeps a short note for everything you paste
// into an AI coding tool, so later sessions know what it showed.
package main

import (
	"os"

	"attachment-memory/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
