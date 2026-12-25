// Command open-composer runs the starter CLI application.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/to-be-continuous/open-composer/internal/core"
)

const (
	defaultKey   = "app:status"
	defaultValue = "ready"
)

func run(ctx context.Context, args []string, out io.Writer) error {
	rawKey := defaultKey
	if len(args) > 0 && args[0] != "" {
		rawKey = args[0]
	}

	val := defaultValue
	if len(args) > 1 && args[1] != "" {
		val = args[1]
	}

	key, err := core.ParseKey(rawKey)
	if err != nil {
		return fmt.Errorf("parse key %q: %w", rawKey, err)
	}

	janitorCtx, cancel := context.WithCancel(ctx)
	store := core.NewStore()
	done := store.StartJanitor(janitorCtx, time.Second)
	defer func() {
		cancel()
		<-done
	}()

	if err := store.Set(key, val, time.Minute); err != nil {
		return fmt.Errorf("store key %q: %w", key.String(), err)
	}

	stored, ok := store.Get(key)
	if !ok {
		return fmt.Errorf("read stored key %q: missing", key.String())
	}

	count := store.Len()
	store.Delete(key)
	store.PurgeExpired()

	if _, err := fmt.Fprintf(out, "%s=%s (active=%d)\n", key.String(), stored, count); err != nil {
		return fmt.Errorf("write output: %w", err)
	}
	return nil
}

func main() {
	ctx := context.Background()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
		logger.ErrorContext(ctx, "command failed", slog.Any("error", err))
		os.Exit(1)
	}
}
