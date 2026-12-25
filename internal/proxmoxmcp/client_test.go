package proxmoxmcp_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/to-be-continuous/open-composer/internal/proxmoxmcp"
)

func TestBridgeUnconfigured(t *testing.T) {
	t.Parallel()

	bridge := proxmoxmcp.NewBridge(proxmoxmcp.Config{})
	t.Cleanup(func() {
		if err := bridge.Close(); err != nil {
			t.Errorf("Close error: %v", err)
		}
	})

	status := bridge.Status(t.Context())
	if status.State != proxmoxmcp.StateUnconfigured {
		t.Fatalf("state = %q, want unconfigured", status.State)
	}

	if _, err := bridge.CallTool(t.Context(), "proxmox_list_nodes", nil); !errors.Is(err, proxmoxmcp.ErrNotConfigured) {
		t.Fatalf("CallTool err = %v, want ErrNotConfigured", err)
	}

	if _, err := bridge.CallTool(t.Context(), "   ", nil); !errors.Is(err, proxmoxmcp.ErrEmptyToolName) {
		t.Fatalf("CallTool empty err = %v, want ErrEmptyToolName", err)
	}
}

func TestBridgeInMemoryProxmoxServer(t *testing.T) {
	t.Parallel()

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	srv := mcp.NewServer(&mcp.Implementation{Name: "proxmox-mcp-mock", Version: "0.1.0"}, nil)

	srv.AddTool(&mcp.Tool{
		Name:        "proxmox_list_nodes",
		Description: "List Proxmox VE cluster nodes.",
		InputSchema: map[string]any{"type": "object"},
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: "pve-node-1: online (CPU 12%)"},
			},
		}, nil
	})

	srv.AddTool(&mcp.Tool{
		Name:        "proxmox_fail",
		Description: "Simulate a Proxmox API error.",
		InputSchema: map[string]any{"type": "object"},
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			IsError: true,
			Content: []mcp.Content{
				&mcp.TextContent{Text: "permission denied"},
			},
		}, nil
	})

	srvSession, err := srv.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("mock server connect error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := srvSession.Close(); closeErr != nil {
			t.Errorf("close server session: %v", closeErr)
		}
	})

	bridge := proxmoxmcp.NewBridge(proxmoxmcp.Config{
		Endpoint:  "in-memory://proxmox-mcp",
		Transport: clientTransport,
	})
	t.Cleanup(func() {
		if closeErr := bridge.Close(); closeErr != nil {
			t.Errorf("close bridge: %v", closeErr)
		}
	})

	status := bridge.Status(t.Context())
	if status.State != proxmoxmcp.StateConnected {
		t.Fatalf("state = %q, lastErr = %q, want connected", status.State, status.LastError)
	}
	if len(status.Tools) != 2 {
		t.Fatalf("len(tools) = %d, want 2", len(status.Tools))
	}

	out, err := bridge.CallTool(t.Context(), "proxmox_list_nodes", map[string]any{})
	if err != nil {
		t.Fatalf("CallTool error = %v", err)
	}
	if !strings.Contains(out, "pve-node-1") {
		t.Fatalf("CallTool output = %q, want pve-node-1", out)
	}

	_, err = bridge.CallTool(t.Context(), "proxmox_fail", map[string]any{})
	if !errors.Is(err, proxmoxmcp.ErrToolExecutionFailed) {
		t.Fatalf("CallTool failing err = %v, want ErrToolExecutionFailed", err)
	}

	if _, err := bridge.CallTool(t.Context(), "proxmox_unknown", map[string]any{}); err == nil {
		t.Fatal("expected error for unknown MCP tool")
	}

	if err := bridge.Close(); err != nil {
		t.Fatalf("first Close error = %v", err)
	}
	if err := bridge.Close(); err != nil {
		t.Fatalf("second Close error = %v", err)
	}
}

func TestBridgeHTTPConnectionError(t *testing.T) {
	t.Parallel()

	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	t.Cleanup(badServer.Close)

	bridge := proxmoxmcp.NewBridge(proxmoxmcp.Config{
		Endpoint:   badServer.URL,
		HTTPClient: &http.Client{Timeout: 2 * time.Second},
	})
	t.Cleanup(func() {
		if err := bridge.Close(); err != nil {
			t.Errorf("close bridge: %v", err)
		}
	})

	status := bridge.Status(t.Context())
	if status.State != proxmoxmcp.StateError || status.LastError == "" {
		t.Fatalf("expected error state, got %+v", status)
	}

	if _, err := bridge.CallTool(t.Context(), "proxmox_list_nodes", nil); err == nil {
		t.Fatal("expected CallTool error on unavailable HTTP server")
	}
}
