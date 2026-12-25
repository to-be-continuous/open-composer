package actor

import (
	"context"

	"ergo.services/ergo/act"
	"ergo.services/ergo/app"
	"ergo.services/ergo/gen"

	"github.com/to-be-continuous/open-composer/internal/agents"
	"github.com/to-be-continuous/open-composer/internal/proxmoxmcp"
)

type supervisorInit struct {
	parentCtx  context.Context
	backends   []agents.Backend
	proxmoxCfg proxmoxmcp.Config
	taskLimit  int
}

type rootSupervisor struct {
	act.Supervisor
}

func newRootSupervisor() gen.ProcessBehavior {
	return &rootSupervisor{}
}

func (s *rootSupervisor) Init(args ...any) (act.SupervisorSpec, error) {
	if len(args) != 1 {
		return act.SupervisorSpec{}, ErrInvalidActorArgs
	}
	cfg, ok := args[0].(supervisorInit)
	if !ok || cfg.parentCtx == nil {
		return act.SupervisorSpec{}, ErrInvalidActorArgs
	}

	return act.SupervisorSpec{
		Type: act.SupervisorTypeOneForOne,
		Children: []act.SupervisorChildSpec{
			{
				Name:    AgentRegistryName,
				Factory: newAgentRegistryActor,
				Args: []any{agentRegistryInit{
					parentCtx: cfg.parentCtx,
					backends:  cfg.backends,
				}},
			},
			{
				Name:    TaskStoreName,
				Factory: newTaskStoreActor,
				Args:    []any{taskStoreInit{limit: cfg.taskLimit}},
			},
			{
				Name:    ProxmoxMCPName,
				Factory: newProxmoxMCPActor,
				Args: []any{proxmoxMCPInit{
					parentCtx: cfg.parentCtx,
					cfg:       cfg.proxmoxCfg,
				}},
			},
		},
		Restart: act.SupervisorRestart{
			Strategy:  act.SupervisorStrategyTransient,
			Intensity: 5,
			Period:    5,
		},
	}, nil
}

type composerApp struct {
	app.Application

	cfg supervisorInit
}

func newComposerApp(cfg supervisorInit) gen.ApplicationBehavior {
	return &composerApp{cfg: cfg}
}

func (a *composerApp) Load(_ ...any) (gen.ApplicationSpec, error) {
	return gen.ApplicationSpec{
		Name:        AppName,
		Description: "Open-Composer unified A2A and Proxmox MCP actor supervision tree",
		Version: gen.Version{
			Name:    "open-composer",
			Release: "0.1.0",
			License: "MIT",
		},
		Mode: gen.ApplicationModePermanent,
		Group: []gen.ApplicationMemberSpec{
			{
				Name:    SupervisorName,
				Factory: newRootSupervisor,
				Args:    []any{a.cfg},
			},
		},
	}, nil
}
