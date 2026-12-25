// Package actor implements the Ergo OTP supervision tree and actors for open-composer.
package actor

import (
	"errors"
	"time"

	"ergo.services/ergo/gen"
	"github.com/a2aproject/a2a-go/v2/a2a"

	"github.com/to-be-continuous/open-composer/internal/agents"
	"github.com/to-be-continuous/open-composer/internal/proxmoxmcp"
)

const (
	// AppName is the registered Ergo application name.
	AppName gen.Atom = "open_composer"
	// SupervisorName is the registered root supervisor process name.
	SupervisorName gen.Atom = "composer_sup"
	// AgentRegistryName is the registered actor name for agent SDK routing.
	AgentRegistryName gen.Atom = "agent_registry"
	// TaskStoreName is the registered actor name for unified A2A task history.
	TaskStoreName gen.Atom = "task_store"
	// ProxmoxMCPName is the registered actor name for the external Proxmox MCP bridge.
	ProxmoxMCPName gen.Atom = "proxmox_mcp"

	defaultCallTimeout = 5 * time.Second
	maxStoredTasks     = 50
)

var (
	// ErrInvalidActorArgs indicates missing or invalid actor initialization arguments.
	ErrInvalidActorArgs = errors.New("invalid actor initialization arguments")
	// ErrUnexpectedResponse indicates an Ergo actor returned an unexpected response type.
	ErrUnexpectedResponse = errors.New("unexpected actor response type")
	// ErrUnsupportedRequest indicates an Ergo actor received an unknown message type.
	ErrUnsupportedRequest = errors.New("unsupported actor request")
)

// TaskRecord captures one unified A2A interaction stored by the task_store actor.
type TaskRecord struct {
	ID           string
	AgentID      agents.ID
	Mode         agents.Mode
	Prompt       string
	Response     string
	State        string
	RemoteTaskID string
	CreatedAt    time.Time
}

type listAgentsReq struct{}

type listAgentsResp struct {
	Agents []agents.Info
}

type getAgentCardReq struct {
	AgentID agents.ID
	BaseURL string
}

type getAgentCardResp struct {
	Card *a2a.AgentCard
	Err  error
}

type invokeAgentReq struct {
	Request agents.InvokeRequest
	Timeout time.Duration
}

type invokeAgentResp struct {
	Response agents.InvokeResponse
	Err      error
}

type recordTaskReq struct {
	Record TaskRecord
}

type recordTaskResp struct {
	Record TaskRecord
}

type listTasksReq struct {
	Limit int
}

type listTasksResp struct {
	Tasks []TaskRecord
}

type getTaskReq struct {
	ID string
}

type getTaskResp struct {
	Record TaskRecord
	Found  bool
}

type cancelTaskReq struct {
	ID string
}

type cancelTaskResp struct {
	Found bool
}

type proxmoxStatusReq struct {
	Timeout time.Duration
}

type proxmoxStatusResp struct {
	Status proxmoxmcp.Status
}

type proxmoxCallReq struct {
	Tool    string
	Args    map[string]any
	Timeout time.Duration
}

type proxmoxCallResp struct {
	Output string
	Err    error
}
