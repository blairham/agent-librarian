// Command librarian is memory hygiene and a tool catalog for coding agents.
package main

import (
	"os"

	"github.com/blairham/agent-librarian/command"
)

func main() { os.Exit(command.Run(os.Args[1:])) }
