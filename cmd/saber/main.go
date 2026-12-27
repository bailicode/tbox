package main

import (
	"os"

	"github.com/bailicode/saber/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
