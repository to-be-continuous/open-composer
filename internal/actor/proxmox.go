package actor

import (
	"context"
	"fmt"

	"ergo.services/ergo/act"
	"ergo.services/ergo/gen"

	"github.com/to-be-continuous/open-composer/internal/proxmoxmcp"
)

type proxmoxMCPActor struct {
	act.Actor

	ctx    context.Context
	cancel context.CancelFunc
	bridge *proxmoxmcp.Bridge
}

type proxmoxMCPInit struct {
	parentCtx context.Context
	cfg       proxmoxmcp.Config
}

func newProxmoxMCPActor() gen.ProcessBehavior {
	return &proxmoxMCPActor{}
}

func (p *proxmoxMCPActor) Init(args ...any) error {
	if len(args) != 1 {
		return ErrInvalidActorArgs
	}
	initCfg, ok := args[0].(proxmoxMCPInit)
	if !ok || initCfg.parentCtx == nil {
		return ErrInvalidActorArgs
	}

	p.ctx, p.cancel = context.WithCancel(initCfg.parentCtx)
	p.bridge = proxmoxmcp.NewBridge(initCfg.cfg)
	return nil
}

func (p *proxmoxMCPActor) HandleCall(_ gen.PID, _ gen.Ref, request any) (any, error) {
	switch req := request.(type) {
	case proxmoxStatusReq:
		timeout := req.Timeout
		if timeout <= 0 {
			timeout = defaultCallTimeout
		}
		callCtx, cancel := context.WithTimeout(p.ctx, timeout)
		defer cancel()

		return proxmoxStatusResp{Status: p.bridge.Status(callCtx)}, nil

	case proxmoxCallReq:
		timeout := req.Timeout
		if timeout <= 0 {
			timeout = defaultCallTimeout
		}
		callCtx, cancel := context.WithTimeout(p.ctx, timeout)
		defer cancel()

		out, err := p.bridge.CallTool(callCtx, req.Tool, req.Args)
		return proxmoxCallResp{Output: out, Err: err}, nil

	default:
		return nil, fmt.Errorf("%w: %T", ErrUnsupportedRequest, request)
	}
}

func (p *proxmoxMCPActor) Terminate(_ error) {
	if p.cancel != nil {
		p.cancel()
	}
	if p.bridge != nil {
		if err := p.bridge.Close(); err != nil {
			p.Log().Warning("close proxmox mcp bridge: %s", err)
		}
	}
}
