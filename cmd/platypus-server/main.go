// Command platypus-server is the server.
package main

import (
	"os"

	"github.com/WangYihang/Platypus/internal/cmd/server"
)

func main() { os.Exit(server.Main()) }
