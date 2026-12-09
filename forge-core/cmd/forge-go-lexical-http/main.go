package main

import (
	"context"
	"os"
	"os/signal"

	"forgeos/forge-core/internal/golexicalhttpcmd"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := golexicalhttpcmd.Command(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
