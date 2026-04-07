package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/offloadml/offload/internal/controller"
)

func main() {
	cfg := controller.LoadConfigFromEnv()
	svc, err := controller.NewService(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize controller: %v\n", err)
		os.Exit(1)
	}
	defer svc.Close()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	log.Printf("offload-controller started namespace=%s redis=%s", cfg.Namespace, cfg.RedisAddr)
	if err := svc.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(os.Stderr, "controller stopped with error: %v\n", err)
		os.Exit(1)
	}
}
