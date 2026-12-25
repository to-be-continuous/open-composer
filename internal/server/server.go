// Package server wires the Ergo actor runtime, unified A2A gateway, Proxmox MCP bridge, and HTML+CSS web UI.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/to-be-continuous/open-composer/internal/a2agw"
	"github.com/to-be-continuous/open-composer/internal/actor"
	"github.com/to-be-continuous/open-composer/internal/agents"
	"github.com/to-be-continuous/open-composer/internal/config"
	"github.com/to-be-continuous/open-composer/internal/proxmoxmcp"
	"github.com/to-be-continuous/open-composer/internal/webui"
)

const (
	httpReadHeaderTimeout = 5 * time.Second
	httpReadTimeout       = 15 * time.Second
	httpWriteTimeout      = 30 * time.Second
	httpIdleTimeout       = 60 * time.Second
	httpMaxHeaderBytes    = 32 * 1024
)

// Options provides optional dependency overrides for wiring Server.
type Options struct {
	Logger           *slog.Logger
	ProxmoxTransport mcp.Transport
	HTTPClient       *http.Client
}

// Server owns the Ergo runtime and hardened HTTP server for open-composer.
type Server struct {
	cfg        config.Config
	logger     *slog.Logger
	runtime    *actor.Runtime
	handler    http.Handler
	httpServer *http.Server
}

// New initializes the Ergo supervision tree, A2A gateway, and HTML+CSS web UI.
func New(ctx context.Context, cfg config.Config, opts Options) (*Server, error) {
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate config: %w", err)
	}

	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: cfg.HTTPTimeout}
	}

	backends := agents.NewDefaultBackends(agents.Endpoints{
		Antigravity: cfg.AntigravityA2AURL,
		Mistral:     cfg.MistralA2AURL,
		Pi:          cfg.PiA2AURL,
	}, httpClient)

	runtime, err := actor.Start(ctx, actor.Options{
		NodeName: cfg.NodeName,
		Backends: backends,
		ProxmoxMCP: proxmoxmcp.Config{
			Endpoint:   cfg.ProxmoxMCPEndpoint,
			Transport:  opts.ProxmoxTransport,
			HTTPClient: httpClient,
		},
		CallTimeout:   cfg.HTTPTimeout,
		DisableLogger: cfg.DisableErgoLogger,
	})
	if err != nil {
		return nil, fmt.Errorf("start actor runtime: %w", err)
	}

	handler, err := buildHandler(ctx, runtime, cfg.BaseURL)
	if err != nil {
		runtime.Stop()
		return nil, err
	}

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: httpReadHeaderTimeout,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
		IdleTimeout:       httpIdleTimeout,
		MaxHeaderBytes:    httpMaxHeaderBytes,
	}

	return &Server{
		cfg:        cfg,
		logger:     logger,
		runtime:    runtime,
		handler:    handler,
		httpServer: httpServer,
	}, nil
}

// Run listens on the configured address and shuts down cleanly when ctx is canceled.
func (s *Server) Run(ctx context.Context) error {
	var lc net.ListenConfig
	listener, err := lc.Listen(ctx, "tcp", s.cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", s.cfg.ListenAddr, err)
	}
	return s.Serve(ctx, listener)
}

// Serve accepts HTTP requests on listener until ctx is canceled, then shuts down gracefully.
func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	errCh := make(chan error, 1)
	go func() {
		err := s.httpServer.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			errCh <- nil
			return
		}
		errCh <- err
	}()

	s.logger.InfoContext(ctx, "open-composer listening",
		slog.String("addr", listener.Addr().String()),
		slog.String("node", s.cfg.NodeName),
	)

	select {
	case serveErr := <-errCh:
		if serveErr != nil {
			return fmt.Errorf("serve http: %w", serveErr)
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.cfg.ShutdownTimeout)
		defer cancel()

		shutdownErr := s.httpServer.Shutdown(shutdownCtx)
		serveErr := <-errCh
		if shutdownErr != nil {
			return fmt.Errorf("shutdown http server: %w", shutdownErr)
		}
		if serveErr != nil {
			return fmt.Errorf("serve http after shutdown: %w", serveErr)
		}
		return nil
	}
}

// Close stops the Ergo runtime and releases resources.
func (s *Server) Close() {
	if s.runtime != nil {
		s.runtime.Stop()
	}
}

func buildHandler(ctx context.Context, runtime *actor.Runtime, baseURL string) (http.Handler, error) {
	mux := http.NewServeMux()

	gateway, err := a2agw.New(ctx, runtime, baseURL)
	if err != nil {
		return nil, fmt.Errorf("init a2a gateway: %w", err)
	}
	gateway.Mount(mux)

	uiHandler, err := webui.New(runtime)
	if err != nil {
		return nil, fmt.Errorf("init web ui: %w", err)
	}
	uiHandler.Mount(mux)

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if !runtime.Healthy() {
			http.Error(w, "unhealthy", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		if _, writeErr := w.Write([]byte("ok\n")); writeErr != nil {
			return
		}
	})

	return mux, nil
}
