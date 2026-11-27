//go:build !windows

package main

import (
	"context"
	"fmt"
	"os"
)

func runDesktop(ctx context.Context, args []string) int {
	fmt.Fprintln(os.Stderr, "Desktop UI requires Windows")
	return 2
}
func attachCLIConsole() {}
