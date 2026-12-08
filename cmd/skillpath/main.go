// Command skillpath builds learning paths toward a role, project or new stack.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/elzaresen/skillpath-go/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Execute(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
