package main

import (
	"context"
	"fmt"
	"io"
	"os"
)

// run is the single entry point of the program. main and the tests both call it.
func run(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	return nil
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
