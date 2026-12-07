package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"

	"s2d/internal/cli"
)

type commandRunner interface {
	Run(context.Context, []string) error
}

var (
	newCLI = func() commandRunner { return cli.New() }
	exit   = os.Exit
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	exit(run(ctx, os.Args[1:], os.Stderr))
}

func run(ctx context.Context, args []string, stderr io.Writer) int {
	if err := newCLI().Run(ctx, args); err != nil {
		var apiError *cli.APIError
		if errors.As(err, &apiError) {
			_ = json.NewEncoder(stderr).Encode(apiError)
			return 1
		}
		fmt.Fprintln(stderr, "Error:", err)
		return 1
	}
	return 0
}
