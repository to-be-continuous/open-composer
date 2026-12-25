// Package a2agw exposes open-composer's unified A2A protocol gateway backed by the Ergo runtime.
package a2agw

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"strings"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

	"github.com/to-be-continuous/open-composer/internal/actor"
	"github.com/to-be-continuous/open-composer/internal/agents"
)

const gatewayVersion = "0.1.0"

// Gateway serves the unified A2A AgentCard, per-agent cards, and JSON-RPC 2.0 endpoint.
type Gateway struct {
	runtime     *actor.Runtime
	baseURL     string
	unifiedCard *a2a.AgentCard
	rpcHandler  http.Handler
	cardHandler http.Handler
}

// New constructs a unified A2A gateway backed by runtime.
func New(ctx context.Context, runtime *actor.Runtime, baseURL string) (*Gateway, error) {
	infos, err := runtime.ListAgents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agents for a2a gateway: %w", err)
	}

	cleanedBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	unifiedCard := buildUnifiedCard(cleanedBase, infos)
	executor := &gatewayExecutor{runtime: runtime}
	reqHandler := a2asrv.NewHandler(executor)

	return &Gateway{
		runtime:     runtime,
		baseURL:     cleanedBase,
		unifiedCard: unifiedCard,
		rpcHandler:  a2asrv.NewJSONRPCHandler(reqHandler),
		cardHandler: a2asrv.NewStaticAgentCardHandler(unifiedCard),
	}, nil
}

// Mount registers A2A discovery and JSON-RPC routes on mux.
func (g *Gateway) Mount(mux *http.ServeMux) {
	mux.Handle("GET "+a2asrv.WellKnownAgentCardPath, g.cardHandler)
	mux.Handle("POST /a2a", g.rpcHandler)
	mux.HandleFunc("GET /agents/{id}/.well-known/agent-card.json", g.handleAgentCard)
}

func (g *Gateway) handleAgentCard(w http.ResponseWriter, r *http.Request) {
	agentID, err := agents.ParseID(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}

	card, err := g.runtime.AgentCard(r.Context(), agentID, g.baseURL)
	if err != nil {
		if errors.Is(err, agents.ErrUnknownAgent) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "failed to load agent card", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if err := json.NewEncoder(w).Encode(card); err != nil {
		http.Error(w, "failed to encode agent card", http.StatusInternalServerError)
	}
}

func buildUnifiedCard(baseURL string, infos []agents.Info) *a2a.AgentCard {
	skills := make([]a2a.AgentSkill, 0, len(infos)+1)
	for _, info := range infos {
		skills = append(skills, a2a.AgentSkill{
			ID:          string(info.ID),
			Name:        info.Name + " via A2A",
			Description: info.Description,
			Tags:        []string{string(info.ID), info.SDK, "a2a"},
		})
	}
	skills = append(skills, a2a.AgentSkill{
		ID:          "proxmox-mcp",
		Name:        "Proxmox MCP Bridge",
		Description: "Connects agents to the external Proxmox MCP server.",
		Tags:        []string{"proxmox", "mcp", "infrastructure"},
	})

	return &a2a.AgentCard{
		Name:        "open-composer",
		Description: "Unified A2A web orchestrator for Antigravity, Mistral, and Pi SDKs with Proxmox MCP bridge.",
		Version:     gatewayVersion,
		SupportedInterfaces: []*a2a.AgentInterface{
			a2a.NewAgentInterface(baseURL+"/a2a", a2a.TransportProtocolJSONRPC),
		},
		Capabilities: a2a.AgentCapabilities{
			Streaming:         false,
			PushNotifications: false,
		},
		DefaultInputModes:  []string{"text/plain"},
		DefaultOutputModes: []string{"text/plain"},
		Skills:             skills,
	}
}

type gatewayExecutor struct {
	runtime *actor.Runtime
}

func (e *gatewayExecutor) Execute(ctx context.Context, execCtx *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		if execCtx == nil || execCtx.Message == nil {
			yield(nil, agents.ErrEmptyPrompt)
			return
		}

		if execCtx.StoredTask == nil {
			if !yield(a2a.NewSubmittedTask(execCtx, execCtx.Message), nil) {
				return
			}
		}

		if !yield(a2a.NewStatusUpdateEvent(execCtx, a2a.TaskStateWorking, nil), nil) {
			return
		}

		agentID, err := resolveAgentID(execCtx)
		if err != nil {
			failMsg := a2a.NewMessageForTask(a2a.MessageRoleAgent, execCtx, a2a.NewTextPart(err.Error()))
			yield(a2a.NewStatusUpdateEvent(execCtx, a2a.TaskStateFailed, failMsg), nil)
			return
		}

		prompt := extractMessageText(execCtx.Message)
		resp, invokeErr := e.runtime.InvokeAgent(ctx, agents.InvokeRequest{
			AgentID:   agentID,
			TaskID:    string(execCtx.TaskID),
			ContextID: execCtx.ContextID,
			Prompt:    prompt,
		})
		if invokeErr != nil {
			e.recordOutcome(ctx, actor.TaskRecord{
				ID:        string(execCtx.TaskID),
				AgentID:   agentID,
				Mode:      agents.ModeSkeleton,
				Prompt:    prompt,
				Response:  invokeErr.Error(),
				State:     "failed",
				CreatedAt: time.Now().UTC(),
			})
			failMsg := a2a.NewMessageForTask(a2a.MessageRoleAgent, execCtx, a2a.NewTextPart(invokeErr.Error()))
			yield(a2a.NewStatusUpdateEvent(execCtx, a2a.TaskStateFailed, failMsg), nil)
			return
		}

		e.recordOutcome(ctx, actor.TaskRecord{
			ID:           string(execCtx.TaskID),
			AgentID:      resp.AgentID,
			Mode:         resp.Mode,
			Prompt:       prompt,
			Response:     resp.Text,
			State:        "completed",
			RemoteTaskID: resp.RemoteTaskID,
			CreatedAt:    time.Now().UTC(),
		})

		if !yield(a2a.NewArtifactEvent(execCtx, a2a.NewTextPart(resp.Text)), nil) {
			return
		}

		doneMsg := a2a.NewMessageForTask(a2a.MessageRoleAgent, execCtx, a2a.NewTextPart(resp.Text))
		yield(a2a.NewStatusUpdateEvent(execCtx, a2a.TaskStateCompleted, doneMsg), nil)
	}
}

func (e *gatewayExecutor) Cancel(ctx context.Context, execCtx *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		if execCtx == nil {
			return
		}
		if _, err := e.runtime.CancelTask(ctx, string(execCtx.TaskID)); err != nil {
			yield(nil, err)
			return
		}
		yield(a2a.NewStatusUpdateEvent(execCtx, a2a.TaskStateCanceled, nil), nil)
	}
}

func (e *gatewayExecutor) recordOutcome(ctx context.Context, rec actor.TaskRecord) {
	if _, err := e.runtime.RecordTask(ctx, rec); err != nil {
		return
	}
}

func resolveAgentID(execCtx *a2asrv.ExecutorContext) (agents.ID, error) {
	if raw, ok := extractStringMeta(execCtx.Metadata, "agent"); ok {
		id, err := agents.ParseID(raw)
		if err != nil {
			return "", fmt.Errorf("resolve request metadata agent: %w", err)
		}
		return id, nil
	}
	if execCtx.Message != nil {
		if raw, ok := extractStringMeta(execCtx.Message.Metadata, "agent"); ok {
			id, err := agents.ParseID(raw)
			if err != nil {
				return "", fmt.Errorf("resolve message metadata agent: %w", err)
			}
			return id, nil
		}
	}
	return agents.IDAntigravity, nil
}

func extractStringMeta(meta map[string]any, key string) (string, bool) {
	if meta == nil {
		return "", false
	}
	val, ok := meta[key]
	if !ok {
		return "", false
	}
	str, ok := val.(string)
	if !ok || strings.TrimSpace(str) == "" {
		return "", false
	}
	return str, true
}

func extractMessageText(msg *a2a.Message) string {
	if msg == nil {
		return ""
	}
	var chunks []string
	for _, part := range msg.Parts {
		if part == nil {
			continue
		}
		if text := strings.TrimSpace(part.Text()); text != "" {
			chunks = append(chunks, text)
		}
	}
	return strings.Join(chunks, "\n")
}
