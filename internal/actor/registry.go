package actor

import (
	"context"
	"fmt"
	"slices"

	"ergo.services/ergo/act"
	"ergo.services/ergo/gen"

	"github.com/to-be-continuous/open-composer/internal/agents"
)

type agentRegistryActor struct {
	act.Actor

	ctx      context.Context
	cancel   context.CancelFunc
	order    []agents.ID
	backends map[agents.ID]agents.Backend
}

type agentRegistryInit struct {
	parentCtx context.Context
	backends  []agents.Backend
}

func newAgentRegistryActor() gen.ProcessBehavior {
	return &agentRegistryActor{}
}

func (a *agentRegistryActor) Init(args ...any) error {
	if len(args) != 1 {
		return ErrInvalidActorArgs
	}
	initCfg, ok := args[0].(agentRegistryInit)
	if !ok || initCfg.parentCtx == nil {
		return ErrInvalidActorArgs
	}

	a.ctx, a.cancel = context.WithCancel(initCfg.parentCtx)
	a.order = make([]agents.ID, 0, len(initCfg.backends))
	a.backends = make(map[agents.ID]agents.Backend, len(initCfg.backends))

	for _, backend := range initCfg.backends {
		if backend == nil {
			continue
		}
		id := backend.ID()
		if _, exists := a.backends[id]; !exists {
			a.order = append(a.order, id)
		}
		a.backends[id] = backend
	}
	return nil
}

func (a *agentRegistryActor) HandleCall(_ gen.PID, _ gen.Ref, request any) (any, error) {
	switch req := request.(type) {
	case listAgentsReq:
		infos := make([]agents.Info, 0, len(a.order))
		for _, id := range a.order {
			if backend, ok := a.backends[id]; ok && backend != nil {
				infos = append(infos, backend.Info())
			}
		}
		return listAgentsResp{Agents: slices.Clip(infos)}, nil

	case getAgentCardReq:
		backend, ok := a.backends[req.AgentID]
		if !ok || backend == nil {
			return getAgentCardResp{Err: fmt.Errorf("%w: %q", agents.ErrUnknownAgent, req.AgentID)}, nil
		}
		return getAgentCardResp{Card: backend.AgentCard(req.BaseURL)}, nil

	case invokeAgentReq:
		backend, ok := a.backends[req.Request.AgentID]
		if !ok || backend == nil {
			return invokeAgentResp{Err: fmt.Errorf("%w: %q", agents.ErrUnknownAgent, req.Request.AgentID)}, nil
		}
		timeout := req.Timeout
		if timeout <= 0 {
			timeout = defaultCallTimeout
		}
		callCtx, cancel := context.WithTimeout(a.ctx, timeout)
		defer cancel()

		resp, err := backend.Invoke(callCtx, req.Request)
		return invokeAgentResp{Response: resp, Err: err}, nil

	default:
		return nil, fmt.Errorf("%w: %T", ErrUnsupportedRequest, request)
	}
}

func (a *agentRegistryActor) Terminate(_ error) {
	if a.cancel != nil {
		a.cancel()
	}
}
