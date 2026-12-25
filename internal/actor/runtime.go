package actor

import (
	"context"
	"fmt"
	"math"
	"time"

	"ergo.services/ergo"
	"ergo.services/ergo/gen"
	"github.com/a2aproject/a2a-go/v2/a2a"

	"github.com/to-be-continuous/open-composer/internal/agents"
	"github.com/to-be-continuous/open-composer/internal/proxmoxmcp"
)

// Options configures the Ergo runtime started for open-composer.
type Options struct {
	NodeName      string
	Backends      []agents.Backend
	ProxmoxMCP    proxmoxmcp.Config
	TaskLimit     int
	CallTimeout   time.Duration
	DisableLogger bool
}

// Runtime wraps an Ergo node and exposes typed synchronous calls to supervised actors.
type Runtime struct {
	node        gen.Node
	callTimeout time.Duration
}

// Start boots the Ergo node with the open-composer supervision tree.
func Start(ctx context.Context, opts Options) (*Runtime, error) {
	callTimeout := opts.CallTimeout
	if callTimeout <= 0 {
		callTimeout = defaultCallTimeout
	}

	supInit := supervisorInit{
		parentCtx:  ctx,
		backends:   opts.Backends,
		proxmoxCfg: opts.ProxmoxMCP,
		taskLimit:  opts.TaskLimit,
	}

	nodeOpts := gen.NodeOptions{
		Applications: []gen.ApplicationBehavior{
			newComposerApp(supInit),
		},
		Network: gen.NetworkOptions{
			Mode: gen.NetworkModeDisabled,
		},
		Log: gen.LogOptions{
			Level: gen.LogLevelWarning,
			DefaultLogger: gen.DefaultLoggerOptions{
				Disable:       opts.DisableLogger,
				DisableBanner: true,
			},
		},
		Version: gen.Version{
			Name:    "open-composer",
			Release: "0.1.0",
			License: "MIT",
		},
	}

	node, err := ergo.StartNode(gen.Atom(opts.NodeName), nodeOpts)
	if err != nil {
		return nil, fmt.Errorf("start ergo node %q: %w", opts.NodeName, err)
	}

	return &Runtime{
		node:        node,
		callTimeout: callTimeout,
	}, nil
}

// Stop gracefully shuts down the Ergo node and waits until all supervised actors terminate.
func (r *Runtime) Stop() {
	if r == nil || r.node == nil {
		return
	}
	r.node.Stop()
	r.node.Wait()
}

// Healthy reports whether the open-composer Ergo application is running.
func (r *Runtime) Healthy() bool {
	if r == nil || r.node == nil {
		return false
	}
	info, err := r.node.ApplicationInfo(AppName)
	if err != nil {
		return false
	}
	return info.State == gen.ApplicationStateRunning
}

// ListAgents returns metadata for all registered agent SDK backends.
func (r *Runtime) ListAgents(ctx context.Context) ([]agents.Info, error) {
	raw, err := r.call(ctx, AgentRegistryName, listAgentsReq{})
	if err != nil {
		return nil, err
	}
	resp, ok := raw.(listAgentsResp)
	if !ok {
		return nil, fmt.Errorf("%w: %T", ErrUnexpectedResponse, raw)
	}
	return resp.Agents, nil
}

// AgentCard returns the A2A AgentCard for one registered agent SDK backend.
func (r *Runtime) AgentCard(ctx context.Context, agentID agents.ID, baseURL string) (*a2a.AgentCard, error) {
	raw, err := r.call(ctx, AgentRegistryName, getAgentCardReq{
		AgentID: agentID,
		BaseURL: baseURL,
	})
	if err != nil {
		return nil, err
	}
	resp, ok := raw.(getAgentCardResp)
	if !ok {
		return nil, fmt.Errorf("%w: %T", ErrUnexpectedResponse, raw)
	}
	if resp.Err != nil {
		return nil, resp.Err
	}
	return resp.Card, nil
}

// InvokeAgent dispatches a unified prompt request to the target agent actor.
func (r *Runtime) InvokeAgent(ctx context.Context, req agents.InvokeRequest) (agents.InvokeResponse, error) {
	timeout := r.effectiveTimeout(ctx)
	raw, err := r.call(ctx, AgentRegistryName, invokeAgentReq{
		Request: req,
		Timeout: timeout,
	})
	if err != nil {
		return agents.InvokeResponse{}, err
	}
	resp, ok := raw.(invokeAgentResp)
	if !ok {
		return agents.InvokeResponse{}, fmt.Errorf("%w: %T", ErrUnexpectedResponse, raw)
	}
	if resp.Err != nil {
		return agents.InvokeResponse{}, resp.Err
	}
	return resp.Response, nil
}

// RecordTask stores or updates a task record inside the task_store actor.
func (r *Runtime) RecordTask(ctx context.Context, rec TaskRecord) (TaskRecord, error) {
	raw, err := r.call(ctx, TaskStoreName, recordTaskReq{Record: rec})
	if err != nil {
		return TaskRecord{}, err
	}
	resp, ok := raw.(recordTaskResp)
	if !ok {
		return TaskRecord{}, fmt.Errorf("%w: %T", ErrUnexpectedResponse, raw)
	}
	return resp.Record, nil
}

// ListTasks retrieves up to limit most recent tasks from the task_store actor.
func (r *Runtime) ListTasks(ctx context.Context, limit int) ([]TaskRecord, error) {
	raw, err := r.call(ctx, TaskStoreName, listTasksReq{Limit: limit})
	if err != nil {
		return nil, err
	}
	resp, ok := raw.(listTasksResp)
	if !ok {
		return nil, fmt.Errorf("%w: %T", ErrUnexpectedResponse, raw)
	}
	return resp.Tasks, nil
}

// GetTask retrieves a single task by ID from the task_store actor.
func (r *Runtime) GetTask(ctx context.Context, id string) (TaskRecord, bool, error) {
	raw, err := r.call(ctx, TaskStoreName, getTaskReq{ID: id})
	if err != nil {
		return TaskRecord{}, false, err
	}
	resp, ok := raw.(getTaskResp)
	if !ok {
		return TaskRecord{}, false, fmt.Errorf("%w: %T", ErrUnexpectedResponse, raw)
	}
	return resp.Record, resp.Found, nil
}

// CancelTask marks a stored task as canceled inside the task_store actor.
func (r *Runtime) CancelTask(ctx context.Context, id string) (bool, error) {
	raw, err := r.call(ctx, TaskStoreName, cancelTaskReq{ID: id})
	if err != nil {
		return false, err
	}
	resp, ok := raw.(cancelTaskResp)
	if !ok {
		return false, fmt.Errorf("%w: %T", ErrUnexpectedResponse, raw)
	}
	return resp.Found, nil
}

// ProxmoxStatus fetches the external Proxmox MCP bridge status and tool catalog.
func (r *Runtime) ProxmoxStatus(ctx context.Context) (proxmoxmcp.Status, error) {
	timeout := r.effectiveTimeout(ctx)
	raw, err := r.call(ctx, ProxmoxMCPName, proxmoxStatusReq{Timeout: timeout})
	if err != nil {
		return proxmoxmcp.Status{}, err
	}
	resp, ok := raw.(proxmoxStatusResp)
	if !ok {
		return proxmoxmcp.Status{}, fmt.Errorf("%w: %T", ErrUnexpectedResponse, raw)
	}
	return resp.Status, nil
}

// CallProxmoxTool executes a named tool on the external Proxmox MCP server.
func (r *Runtime) CallProxmoxTool(ctx context.Context, tool string, args map[string]any) (string, error) {
	timeout := r.effectiveTimeout(ctx)
	raw, err := r.call(ctx, ProxmoxMCPName, proxmoxCallReq{
		Tool:    tool,
		Args:    args,
		Timeout: timeout,
	})
	if err != nil {
		return "", err
	}
	resp, ok := raw.(proxmoxCallResp)
	if !ok {
		return "", fmt.Errorf("%w: %T", ErrUnexpectedResponse, raw)
	}
	if resp.Err != nil {
		return "", resp.Err
	}
	return resp.Output, nil
}

func (r *Runtime) call(ctx context.Context, target gen.Atom, req any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("context canceled before calling actor %s: %w", target, err)
	}

	timeoutSec := durationToWholeSeconds(r.effectiveTimeout(ctx))
	resp, err := r.node.CallWithTimeout(target, req, timeoutSec)
	if err != nil {
		return nil, fmt.Errorf("call actor %s: %w", target, err)
	}
	return resp, nil
}

func (r *Runtime) effectiveTimeout(ctx context.Context) time.Duration {
	timeout := r.callTimeout
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining > 0 && remaining < timeout {
			return remaining
		}
	}
	return timeout
}

func durationToWholeSeconds(d time.Duration) int {
	sec := int(math.Ceil(d.Seconds()))
	if sec < 1 {
		return 1
	}
	return sec
}
