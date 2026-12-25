// Package proxmoxmcp implements the MCP client bridge to the external Proxmox MCP server.
package proxmoxmcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultHTTPTimeout = 10 * time.Second
	clientName         = "open-composer-proxmox-mcp"
	clientVersion      = "0.1.0"
)

// State describes the current connection state of the external Proxmox MCP bridge.
type State string

const (
	// StateUnconfigured means no external Proxmox MCP endpoint or transport is set yet.
	StateUnconfigured State = "unconfigured"
	// StateReady means an endpoint or transport is configured and awaits the first connection.
	StateReady State = "ready"
	// StateConnected means an active MCP client session is connected to the Proxmox MCP server.
	StateConnected State = "connected"
	// StateError means the last connection or refresh attempt returned an error.
	StateError State = "error"
)

var (
	// ErrNotConfigured indicates that no Proxmox MCP server endpoint or transport is configured.
	ErrNotConfigured = errors.New("proxmox mcp endpoint is not configured")
	// ErrEmptyToolName indicates that a tool invocation omitted the tool name.
	ErrEmptyToolName = errors.New("mcp tool name must not be empty")
	// ErrToolExecutionFailed indicates that the remote MCP server returned an error tool result.
	ErrToolExecutionFailed = errors.New("proxmox mcp tool returned error")
)

// Config configures the external Proxmox MCP client bridge.
type Config struct {
	Endpoint   string
	Transport  mcp.Transport
	HTTPClient *http.Client
}

// ToolInfo summarizes one tool advertised by the external Proxmox MCP server.
type ToolInfo struct {
	Name        string
	Description string
}

// Status reports the current state and discovered tools of the Proxmox MCP bridge.
type Status struct {
	State     State
	Endpoint  string
	Tools     []ToolInfo
	LastError string
}

// Bridge manages an MCP client session to an external Proxmox MCP server.
// Instances are owned by the proxmox_mcp Ergo actor and are not safe for concurrent callers.
type Bridge struct {
	cfg     Config
	client  *mcp.Client
	session *mcp.ClientSession
	status  Status
}

// NewBridge constructs a Proxmox MCP client bridge from cfg.
func NewBridge(cfg Config) *Bridge {
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: defaultHTTPTimeout}
	}

	initialState := StateUnconfigured
	if cfg.Transport != nil || cfg.Endpoint != "" {
		initialState = StateReady
	}

	return &Bridge{
		cfg: cfg,
		client: mcp.NewClient(&mcp.Implementation{
			Name:    clientName,
			Version: clientVersion,
		}, nil),
		status: Status{
			State:    initialState,
			Endpoint: cfg.Endpoint,
		},
	}
}

// Status refreshes the Proxmox MCP session and tool catalog when configured and returns a snapshot.
func (b *Bridge) Status(ctx context.Context) Status {
	if b.cfg.Transport == nil && b.cfg.Endpoint == "" {
		return b.snapshot()
	}

	if err := b.ensureConnected(ctx); err != nil {
		b.status.State = StateError
		b.status.LastError = err.Error()
		return b.snapshot()
	}

	tools, err := b.listTools(ctx)
	if err != nil {
		b.status.State = StateError
		b.status.LastError = err.Error()
		return b.snapshot()
	}

	b.status.State = StateConnected
	b.status.Tools = tools
	b.status.LastError = ""
	return b.snapshot()
}

// CallTool invokes a named tool on the connected external Proxmox MCP server.
func (b *Bridge) CallTool(ctx context.Context, name string, args map[string]any) (string, error) {
	toolName := strings.TrimSpace(name)
	if toolName == "" {
		return "", ErrEmptyToolName
	}
	if b.cfg.Transport == nil && b.cfg.Endpoint == "" {
		return "", ErrNotConfigured
	}
	if err := b.ensureConnected(ctx); err != nil {
		b.status.State = StateError
		b.status.LastError = err.Error()
		return "", err
	}

	res, err := b.session.CallTool(ctx, &mcp.CallToolParams{
		Name:      toolName,
		Arguments: args,
	})
	if err != nil {
		b.status.State = StateError
		b.status.LastError = err.Error()
		return "", fmt.Errorf("call proxmox mcp tool %q: %w", toolName, err)
	}
	if res == nil {
		return "", nil
	}

	text := extractToolText(res)
	if res.IsError {
		return "", fmt.Errorf("%w %q: %s", ErrToolExecutionFailed, toolName, text)
	}
	return text, nil
}

// Close closes any open MCP client session.
func (b *Bridge) Close() error {
	if b.session == nil {
		return nil
	}
	err := b.session.Close()
	b.session = nil
	if err != nil {
		return fmt.Errorf("close proxmox mcp session: %w", err)
	}
	return nil
}

func (b *Bridge) ensureConnected(ctx context.Context) error {
	if b.session != nil {
		return nil
	}

	transport := b.cfg.Transport
	if transport == nil {
		transport = &mcp.StreamableClientTransport{
			Endpoint:             b.cfg.Endpoint,
			HTTPClient:           b.cfg.HTTPClient,
			DisableStandaloneSSE: true,
		}
	}

	session, err := b.client.Connect(ctx, transport, nil)
	if err != nil {
		return fmt.Errorf("connect proxmox mcp: %w", err)
	}
	b.session = session
	b.status.State = StateConnected
	b.status.LastError = ""
	return nil
}

func (b *Bridge) listTools(ctx context.Context) ([]ToolInfo, error) {
	if b.session == nil {
		return nil, ErrNotConfigured
	}

	result, err := b.session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		return nil, fmt.Errorf("list proxmox mcp tools: %w", err)
	}
	if result == nil {
		return nil, nil
	}

	tools := make([]ToolInfo, 0, len(result.Tools))
	for _, tool := range result.Tools {
		if tool == nil {
			continue
		}
		tools = append(tools, ToolInfo{
			Name:        tool.Name,
			Description: tool.Description,
		})
	}
	return slices.Clip(tools), nil
}

func (b *Bridge) snapshot() Status {
	return Status{
		State:     b.status.State,
		Endpoint:  b.status.Endpoint,
		Tools:     slices.Clone(b.status.Tools),
		LastError: b.status.LastError,
	}
}

func extractToolText(res *mcp.CallToolResult) string {
	var chunks []string
	for _, content := range res.Content {
		if textContent, ok := content.(*mcp.TextContent); ok && textContent != nil {
			if trimmed := strings.TrimSpace(textContent.Text); trimmed != "" {
				chunks = append(chunks, trimmed)
			}
		}
	}
	return strings.Join(chunks, "\n")
}
