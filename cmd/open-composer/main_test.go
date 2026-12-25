package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/to-be-continuous/open-composer/internal/core"
)

func TestRunCLI(t *testing.T) {
	t.Parallel()

	t.Run("default arguments", func(t *testing.T) {
		t.Parallel()

		var buf bytes.Buffer
		if err := run(t.Context(), nil, &buf); err != nil {
			t.Fatalf("run() unexpected error: %v", err)
		}
		if got, want := buf.String(), "app:status=ready (active=1)\n"; got != want {
			t.Fatalf("output = %q, want %q", got, want)
		}
	})

	t.Run("custom key and value", func(t *testing.T) {
		t.Parallel()

		var buf bytes.Buffer
		if err := run(t.Context(), []string{"svc:mode", "strict"}, &buf); err != nil {
			t.Fatalf("run() unexpected error: %v", err)
		}
		if !strings.Contains(buf.String(), "svc:mode=strict") {
			t.Fatalf("output = %q, want substring %q", buf.String(), "svc:mode=strict")
		}
	})

	t.Run("invalid key", func(t *testing.T) {
		t.Parallel()

		var buf bytes.Buffer
		err := run(t.Context(), []string{"INVALID"}, &buf)
		if !errors.Is(err, core.ErrInvalidKey) {
			t.Fatalf("run() error = %v, want %v", err, core.ErrInvalidKey)
		}
	})
}
