package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func TestRunGracefulShutdown(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()

	var logBuf bytes.Buffer
	err := run(ctx, []string{
		"-addr", "127.0.0.1:0",
		"-node-name", "main-test@localhost",
	}, func(string) string { return "" }, &logBuf)
	if err != nil {
		t.Fatalf("run returned unexpected error: %v", err)
	}
	if !strings.Contains(logBuf.String(), "open-composer listening") {
		t.Fatalf("expected startup log message, got %q", logBuf.String())
	}
}

func TestRunRejectsInvalidConfig(t *testing.T) {
	t.Parallel()

	var logBuf bytes.Buffer
	err := run(t.Context(), []string{"-addr", "invalid"}, func(string) string { return "" }, &logBuf)
	if err == nil {
		t.Fatal("expected error for invalid config, got nil")
	}
}
