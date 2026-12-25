package server_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/to-be-continuous/open-composer/internal/config"
	"github.com/to-be-continuous/open-composer/internal/server"
	"github.com/to-be-continuous/open-composer/internal/webui"
)

var srvNodeSeq atomic.Uint64

func TestServerEndToEndLifecycle(t *testing.T) {
	t.Parallel()

	var lc net.ListenConfig
	listener, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ephemeral port: %v", err)
	}

	addr := listener.Addr().String()
	cfg := config.Default()
	cfg.ListenAddr = addr
	cfg.BaseURL = "http://" + addr
	cfg.NodeName = fmt.Sprintf("server-%d@localhost", srvNodeSeq.Add(1))
	cfg.DisableErgoLogger = true

	srv, err := server.New(t.Context(), cfg, server.Options{
		Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatalf("server.New error: %v", err)
	}
	t.Cleanup(srv.Close)

	runCtx, cancel := context.WithCancel(t.Context())
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.Serve(runCtx, listener)
	}()

	httpClient := &http.Client{Timeout: 5 * time.Second}

	healthReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, cfg.BaseURL+"/healthz", nil)
	if err != nil {
		t.Fatalf("health req: %v", err)
	}
	healthResp, err := httpClient.Do(healthReq)
	if err != nil {
		t.Fatalf("GET /healthz error: %v", err)
	}
	if healthResp == nil {
		t.Fatal("nil health response")
	}
	if closeErr := healthResp.Body.Close(); closeErr != nil {
		t.Fatalf("close health body: %v", closeErr)
	}
	if healthResp.StatusCode != http.StatusOK {
		t.Fatalf("/healthz status = %d, want 200", healthResp.StatusCode)
	}

	homeReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, cfg.BaseURL+"/", nil)
	if err != nil {
		t.Fatalf("home req: %v", err)
	}
	homeResp, err := httpClient.Do(homeReq)
	if err != nil {
		t.Fatalf("GET / error: %v", err)
	}
	if homeResp == nil {
		t.Fatal("nil home response")
	}
	homeBody, err := io.ReadAll(homeResp.Body)
	if closeErr := homeResp.Body.Close(); closeErr != nil {
		t.Fatalf("close home body: %v", closeErr)
	}
	if err != nil {
		t.Fatalf("read home body: %v", err)
	}
	if homeResp.StatusCode != http.StatusOK || len(homeBody) > webui.MaxPageBytes {
		t.Fatalf("GET / status=%d len=%d", homeResp.StatusCode, len(homeBody))
	}

	// Stop the Ergo runtime before HTTP shutdown and verify /healthz reports 503.
	srv.Close()
	unhealthyReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, cfg.BaseURL+"/healthz", nil)
	if err != nil {
		t.Fatalf("unhealthy req: %v", err)
	}
	unhealthyResp, err := httpClient.Do(unhealthyReq)
	if err != nil {
		t.Fatalf("GET /healthz after Close error: %v", err)
	}
	if unhealthyResp == nil {
		t.Fatal("nil unhealthy response")
	}
	if closeErr := unhealthyResp.Body.Close(); closeErr != nil {
		t.Fatalf("close unhealthy body: %v", closeErr)
	}
	if unhealthyResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("/healthz after Close status = %d, want 503", unhealthyResp.StatusCode)
	}

	cancel()
	if err := <-serveDone; err != nil {
		t.Fatalf("Serve returned error after cancel: %v", err)
	}
}

func TestServerRunAndValidationError(t *testing.T) {
	t.Parallel()

	badCfg := config.Default()
	badCfg.ListenAddr = "invalid"
	if _, err := server.New(t.Context(), badCfg, server.Options{}); err == nil {
		t.Fatal("expected error for invalid config")
	}

	cfg := config.Default()
	cfg.ListenAddr = "127.0.0.1:0"
	cfg.NodeName = fmt.Sprintf("server-run-%d@localhost", srvNodeSeq.Add(1))
	cfg.DisableErgoLogger = true

	srv, err := server.New(t.Context(), cfg, server.Options{
		Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatalf("server.New error: %v", err)
	}
	t.Cleanup(srv.Close)

	runCtx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	if err := srv.Run(runCtx); err != nil {
		t.Fatalf("srv.Run returned error: %v", err)
	}
}
