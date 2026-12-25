// Package agents defines unified A2A adapters for Antigravity, Mistral, and Pi SDKs.
package agents

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/a2aproject/a2a-go/v2/a2a"
)

// ID identifies a supported agent SDK backend.
type ID string

const (
	// IDAntigravity identifies the Antigravity agent SDK adapter.
	IDAntigravity ID = "antigravity"
	// IDMistral identifies the Mistral agent SDK adapter.
	IDMistral ID = "mistral"
	// IDPi identifies the Pi agent SDK adapter.
	IDPi ID = "pi"
)

// Mode describes how an agent backend executes prompts.
type Mode string

const (
	// ModeSkeleton runs locally as a deterministic skeleton stub until a remote SDK or A2A endpoint is configured.
	ModeSkeleton Mode = "skeleton"
	// ModeRemoteA2A forwards requests over JSON-RPC A2A to a configured remote agent endpoint.
	ModeRemoteA2A Mode = "remote-a2a"
)

var (
	// ErrUnknownAgent indicates that a requested agent identifier is not registered.
	ErrUnknownAgent = errors.New("unknown agent id")
	// ErrEmptyPrompt indicates that an invocation prompt was empty after trimming whitespace.
	ErrEmptyPrompt = errors.New("prompt must not be empty")
	// ErrPromptTooLong indicates that a prompt exceeded the safe skeleton limit.
	ErrPromptTooLong = errors.New("prompt exceeds maximum length")
)

// MaxPromptBytes caps incoming prompt payloads to protect page and actor budgets.
const MaxPromptBytes = 4096

// Info summarizes an agent backend for the UI and A2A gateway.
type Info struct {
	ID          ID
	Name        string
	SDK         string
	Description string
	Mode        Mode
	Endpoint    string
	CardPath    string
	Skills      []string
}

// InvokeRequest carries a unified prompt request to an agent backend.
type InvokeRequest struct {
	AgentID   ID
	TaskID    string
	ContextID string
	Prompt    string
}

// InvokeResponse carries the unified text output returned by an agent backend.
type InvokeResponse struct {
	AgentID      ID
	Mode         Mode
	Text         string
	RemoteTaskID string
}

// Backend adapts a specific agent SDK behind a common A2A-compatible contract.
type Backend interface {
	ID() ID
	Info() Info
	AgentCard(baseURL string) *a2a.AgentCard
	Invoke(ctx context.Context, req InvokeRequest) (InvokeResponse, error)
}

// ParseID normalizes and validates an agent identifier string.
func ParseID(raw string) (ID, error) {
	switch ID(strings.ToLower(strings.TrimSpace(raw))) {
	case IDAntigravity:
		return IDAntigravity, nil
	case IDMistral:
		return IDMistral, nil
	case IDPi:
		return IDPi, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrUnknownAgent, raw)
	}
}

// ValidatePrompt checks that a prompt is non-empty and within MaxPromptBytes.
func ValidatePrompt(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return "", ErrEmptyPrompt
	}
	if len(cleaned) > MaxPromptBytes {
		return "", fmt.Errorf("%w (%d > %d)", ErrPromptTooLong, len(cleaned), MaxPromptBytes)
	}
	return cleaned, nil
}
