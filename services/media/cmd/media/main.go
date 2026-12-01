package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/TruongHoang2004/Hexta/services/media/internal/bootstrap"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if bootstrap.Healthcheck(ctx) != nil {
			os.Exit(1)
		}
		return
	}
	if bootstrap.Run(ctx) != nil {
		fmt.Fprintln(os.Stderr, "media stopped: check configuration and infrastructure")
		os.Exit(1)
	}
}
