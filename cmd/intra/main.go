package main

import (
	"os"

	"github.com/emreakdik/42-cli/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Stderr))
}
