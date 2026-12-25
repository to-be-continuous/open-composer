package actor_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/to-be-continuous/open-composer/internal/actor"
	"github.com/to-be-continuous/open-composer/internal/agents"
	"github.com/to-be-continuous/open-composer/internal/proxmoxmcp"
)

var nodeSeq atomic.Uint64

func nextNodeName(prefix string) string {
	return fmt.Sprintf("%s-%d@localhost", prefix, nodeSeq.Add(1))
}

func startMockProxmoxMCP(t *testing.T) mcp.Transport {
	t.Helper()

	srvTransport, clientTransport := mcp.NewInMemoryTransports()
	srv := mcp.NewServer(&mcp.Implementation{Name: "proxmox-mock", Version: "0.1.0"}, nil)
	srv.AddTool(&mcp.Tool{
		Name:        "proxmox_list_vms",
		Description: "List QEMU VMs on Proxmox VE.",
		InputSchema: map[string]any{"type": "object"},
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "vm-100: running"}},
		}, nil
	})

	session, err := srv.Connect(t.Context(), srvTransport, nil)
	if err != nil {
		t.Fatalf("connect mock mcp server: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := session.Close(); closeErr != nil {
			t.Errorf("close mock mcp server session: %v", closeErr)
		}
	})
	return clientTransport
}

func TestRuntimeSupervisionAndActors(t *testing.T) {
	t.Parallel()

	mcpTransport := startMockProxmoxMCP(t)
	rt, err := actor.Start(t.Context(), actor.Options{
		NodeName: nextNodeName("runtime"),
		Backends: agents.NewDefaultBackends(agents.Endpoints{}, nil),
		ProxmoxMCP: proxmoxmcp.Config{
			Endpoint:  "in-memory://proxmox-mcp",
			Transport: mcpTransport,
		},
		TaskLimit:     2,
		CallTimeout:   5 * time.Second,
		DisableLogger: true,
	})
	if err != nil {
		t.Fatalf("actor.Start error: %v", err)
	}
	t.Cleanup(rt.Stop)

	if !rt.Healthy() {
		t.Fatal("expected Ergo runtime to be healthy")
	}

	infos, err := rt.ListAgents(t.Context())
	if err != nil {
		t.Fatalf("ListAgents error: %v", err)
	}
	if len(infos) != 3 {
		t.Fatalf("len(infos) = %d, want 3", len(infos))
	}

	card, err := rt.AgentCard(t.Context(), agents.IDPi, "http://127.0.0.1:8080")
	if err != nil || card == nil || card.Name != "open-composer:pi" {
		t.Fatalf("AgentCard(pi) = %v, %v", card, err)
	}
	if _, cardErr := rt.AgentCard(t.Context(), agents.ID("missing"), "http://127.0.0.1:8080"); !errors.Is(cardErr, agents.ErrUnknownAgent) {
		t.Fatalf("AgentCard(missing) err = %v, want ErrUnknownAgent", cardErr)
	}

	resp, err := rt.InvokeAgent(t.Context(), agents.InvokeRequest{
		AgentID: agents.IDMistral,
		Prompt:  "Check cluster status",
	})
	if err != nil {
		t.Fatalf("InvokeAgent error: %v", err)
	}
	if resp.AgentID != agents.IDMistral {
		t.Fatalf("AgentID = %q, want mistral", resp.AgentID)
	}

	if _, invErr := rt.InvokeAgent(t.Context(), agents.InvokeRequest{
		AgentID: agents.ID("missing"),
		Prompt:  "hello",
	}); !errors.Is(invErr, agents.ErrUnknownAgent) {
		t.Fatalf("InvokeAgent(missing) err = %v, want ErrUnknownAgent", invErr)
	}

	// Verify bounded task store eviction (TaskLimit = 2) and in-place update.
	rec1, err := rt.RecordTask(t.Context(), actor.TaskRecord{AgentID: agents.IDAntigravity, Prompt: "p1", Response: "r1"})
	if err != nil {
		t.Fatalf("RecordTask 1 error: %v", err)
	}
	rec2, err := rt.RecordTask(t.Context(), actor.TaskRecord{AgentID: agents.IDMistral, Prompt: "p2", Response: "r2"})
	if err != nil {
		t.Fatalf("RecordTask 2 error: %v", err)
	}
	rec3, err := rt.RecordTask(t.Context(), actor.TaskRecord{AgentID: agents.IDPi, Prompt: "p3", Response: "r3"})
	if err != nil {
		t.Fatalf("RecordTask 3 error: %v", err)
	}
	if _, updErr := rt.RecordTask(t.Context(), actor.TaskRecord{ID: rec3.ID, AgentID: agents.IDPi, Prompt: "p3-updated", Response: "r3"}); updErr != nil {
		t.Fatalf("RecordTask update error: %v", updErr)
	}

	tasks, err := rt.ListTasks(t.Context(), 10)
	if err != nil {
		t.Fatalf("ListTasks error: %v", err)
	}
	if len(tasks) != 2 || tasks[0].ID != rec3.ID || tasks[1].ID != rec2.ID {
		t.Fatalf("unexpected task ring buffer: %+v (rec1=%s)", tasks, rec1.ID)
	}

	gotRec, found, err := rt.GetTask(t.Context(), rec3.ID)
	if err != nil || !found || gotRec.Prompt != "p3-updated" {
		t.Fatalf("GetTask(%s) = %+v, %v, %v", rec3.ID, gotRec, found, err)
	}
	if _, missingFound, getErr := rt.GetTask(t.Context(), "task-missing"); getErr != nil || missingFound {
		t.Fatalf("GetTask(missing) = %v, %v", missingFound, getErr)
	}

	canceled, err := rt.CancelTask(t.Context(), rec3.ID)
	if err != nil || !canceled {
		t.Fatalf("CancelTask(%s) = %v, %v", rec3.ID, canceled, err)
	}
	gotRec, _, err = rt.GetTask(t.Context(), rec3.ID)
	if err != nil || gotRec.State != "canceled" {
		t.Fatalf("expected canceled state, got %+v, err=%v", gotRec, err)
	}

	canceledMissing, err := rt.CancelTask(t.Context(), "task-9999")
	if err != nil || canceledMissing {
		t.Fatalf("CancelTask missing = %v, %v", canceledMissing, err)
	}

	deadlineCtx, cancelDeadline := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancelDeadline()

	status, err := rt.ProxmoxStatus(deadlineCtx)
	if err != nil {
		t.Fatalf("ProxmoxStatus error: %v", err)
	}
	if status.State != proxmoxmcp.StateConnected || len(status.Tools) != 1 {
		t.Fatalf("unexpected Proxmox status: %+v", status)
	}

	toolOut, err := rt.CallProxmoxTool(deadlineCtx, "proxmox_list_vms", map[string]any{})
	if err != nil || toolOut != "vm-100: running" {
		t.Fatalf("CallProxmoxTool = %q, %v", toolOut, err)
	}
}

func TestRuntimeErrorsAndShutdown(t *testing.T) {
	t.Parallel()

	if _, startErr := actor.Start(t.Context(), actor.Options{
		NodeName:      "invalid-node-name",
		DisableLogger: true,
	}); startErr == nil {
		t.Fatal("expected error starting Ergo node with invalid name")
	}

	rt, err := actor.Start(t.Context(), actor.Options{
		NodeName:      nextNodeName("cancel"),
		Backends:      agents.NewDefaultBackends(agents.Endpoints{}, nil),
		DisableLogger: true,
	})
	if err != nil {
		t.Fatalf("actor.Start error: %v", err)
	}

	if _, callErr := rt.CallProxmoxTool(t.Context(), "proxmox_list_vms", nil); !errors.Is(callErr, proxmoxmcp.ErrNotConfigured) {
		t.Fatalf("unconfigured CallProxmoxTool err = %v, want ErrNotConfigured", callErr)
	}

	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, listErr := rt.ListAgents(canceledCtx); !errors.Is(listErr, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", listErr)
	}

	rt.Stop()
	if rt.Healthy() {
		t.Fatal("expected Healthy() == false after Stop()")
	}

	var nilRT *actor.Runtime
	nilRT.Stop()
	if nilRT.Healthy() {
		t.Fatal("expected nil Runtime Healthy() == false")
	}

	if _, err := rt.ListAgents(t.Context()); err == nil {
		t.Fatal("expected ListAgents error on stopped runtime")
	}
	if _, err := rt.AgentCard(t.Context(), agents.IDPi, "http://127.0.0.1:8080"); err == nil {
		t.Fatal("expected AgentCard error on stopped runtime")
	}
	if _, err := rt.InvokeAgent(t.Context(), agents.InvokeRequest{AgentID: agents.IDPi, Prompt: "hi"}); err == nil {
		t.Fatal("expected InvokeAgent error on stopped runtime")
	}
	if _, err := rt.RecordTask(t.Context(), actor.TaskRecord{Prompt: "hi"}); err == nil {
		t.Fatal("expected RecordTask error on stopped runtime")
	}
	if _, err := rt.ListTasks(t.Context(), 5); err == nil {
		t.Fatal("expected ListTasks error on stopped runtime")
	}
	if _, _, err := rt.GetTask(t.Context(), "task-0001"); err == nil {
		t.Fatal("expected GetTask error on stopped runtime")
	}
	if _, err := rt.CancelTask(t.Context(), "task-0001"); err == nil {
		t.Fatal("expected CancelTask error on stopped runtime")
	}
	if _, err := rt.ProxmoxStatus(t.Context()); err == nil {
		t.Fatal("expected ProxmoxStatus error on stopped runtime")
	}
	if _, err := rt.CallProxmoxTool(t.Context(), "proxmox_list_vms", nil); err == nil {
		t.Fatal("expected CallProxmoxTool error on stopped runtime")
	}
}
