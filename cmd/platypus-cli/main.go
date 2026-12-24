// Command platypus-cli is the tool for the machine of an operator or a plugin
// author.
package main

import (
	"os"

	"github.com/WangYihang/Platypus/internal/cmd/cli"
)

func main() { os.Exit(cli.Main()) }
