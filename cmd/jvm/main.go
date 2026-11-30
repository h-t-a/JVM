package main

import (
	"context"
	"fmt"
	"os"

	"github.com/h-t-a/jvm/internal/cli"
)

var (
	version = "0.1.0-dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	app, err := cli.NewApp("", version, commit, date, os.Stdout, os.Stderr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	os.Exit(app.Run(context.Background(), os.Args[1:]))
}
