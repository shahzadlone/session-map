package main

import (
	"os"

	"github.com/shahzadlone/session-map/internal/sessionmap"
)

func main() {
	os.Exit(sessionmap.ExitCode(sessionmap.Run(os.Args[1:])))
}
