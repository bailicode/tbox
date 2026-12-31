package main

import (
	"os"

	"github.com/bailicode/tbox/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
