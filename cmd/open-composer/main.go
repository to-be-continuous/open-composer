// Command open-composer runs the unified A2A web orchestrator backed by Ergo and Proxmox MCP.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/to-be-continuous/open-composer/internal/config"
	"github.com/to-be-continuous/open-composer/internal/server"
)

func run(ctx context.Context, args []string, getenv func(string) string, errOut io.Writer) error {
	cfg, err := config.Parse(args, getenv)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	logger := slog.New(slog.NewTextHandler(errOut, nil))
	srv, err := server.New(ctx, cfg, server.Options{Logger: logger})
	if err != nil {
		return fmt.Errorf("create server: %w", err)
	}
	defer srv.Close()

	if err := srv.Run(ctx); err != nil {
		return fmt.Errorf("run server: %w", err)
	}
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Getenv, os.Stderr)
	stop()
	if err != nil {
		logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
		logger.ErrorContext(ctx, "open-composer exited with error", slog.Any("error", err))
		os.Exit(1)
	}
}
