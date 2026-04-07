package main

import (
	"context"
	"fmt"
	"os"

	"github.com/offloadml/offload/internal/runner"
)

func main() {
	if err := runner.Run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "runner error: %v\n", err)
		os.Exit(1)
	}
}
