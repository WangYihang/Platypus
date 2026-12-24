// Command platypus-agent connects a host to a server.
package main

import (
	"os"

	"github.com/WangYihang/Platypus/internal/cmd/agent"
)

func main() { os.Exit(agent.Main()) }
