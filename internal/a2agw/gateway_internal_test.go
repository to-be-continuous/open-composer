package a2agw

import (
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

	"github.com/to-be-continuous/open-composer/internal/actor"
	"github.com/to-be-continuous/open-composer/internal/agents"
)

var internalNodeSeq atomic.Uint64

func TestGatewayExecutorCancelAndErrorPaths(t *testing.T) {
	t.Parallel()

	rt, err := actor.Start(t.Context(), actor.Options{
		NodeName:      fmt.Sprintf("a2agw-int-%d@localhost", internalNodeSeq.Add(1)),
		Backends:      agents.NewDefaultBackends(agents.Endpoints{}, nil),
		DisableLogger: true,
	})
	if err != nil {
		t.Fatalf("actor.Start: %v", err)
	}
	t.Cleanup(rt.Stop)

	rec, err := rt.RecordTask(t.Context(), actor.TaskRecord{
		ID:      "task-cancel-1",
		AgentID: agents.IDAntigravity,
		Prompt:  "long task",
		State:   "working",
	})
	if err != nil {
		t.Fatalf("RecordTask: %v", err)
	}

	exec := &gatewayExecutor{runtime: rt}

	// Cancel a valid task emits TaskStateCanceled and updates Ergo task_store.
	execCtx := &a2asrv.ExecutorContext{
		TaskID:    a2a.TaskID(rec.ID),
		ContextID: "ctx-1",
	}
	var canceledEvent bool
	for ev, evErr := range exec.Cancel(t.Context(), execCtx) {
		if evErr != nil {
			t.Fatalf("Cancel error: %v", evErr)
		}
		if statusEv, ok := ev.(*a2a.TaskStatusUpdateEvent); ok && statusEv.Status.State == a2a.TaskStateCanceled {
			canceledEvent = true
		}
	}
	if !canceledEvent {
		t.Fatal("expected TaskStateCanceled event from Cancel")
	}

	stored, found, err := rt.GetTask(t.Context(), rec.ID)
	if err != nil || !found || stored.State != "canceled" {
		t.Fatalf("expected stored task canceled, got %+v found=%v err=%v", stored, found, err)
	}

	// Nil ExecutorContext on Execute yields ErrEmptyPrompt; Cancel is a safe no-op.
	var gotNilErr bool
	for _, evErr := range exec.Execute(t.Context(), nil) {
		if evErr != nil {
			gotNilErr = true
		}
	}
	if !gotNilErr {
		t.Fatal("expected error for nil ExecutorContext in Execute")
	}
	for ev, cancelErr := range exec.Cancel(t.Context(), nil) {
		t.Fatalf("expected no events for nil ExecutorContext in Cancel, got ev=%v err=%v", ev, cancelErr)
	}

	// Invalid request metadata agent returns error.
	if _, resolveErr := resolveAgentID(&a2asrv.ExecutorContext{
		Metadata: map[string]any{"agent": "bad-agent"},
	}); resolveErr == nil {
		t.Fatal("expected error for invalid request metadata agent")
	}

	// Stopped runtime causes New and Cancel to return errors cleanly.
	rt.Stop()
	if _, newErr := New(t.Context(), rt, "http://127.0.0.1:8080"); newErr == nil {
		t.Fatal("expected a2agw.New error on stopped runtime")
	}
	var gotCancelErr bool
	for _, evErr := range exec.Cancel(t.Context(), execCtx) {
		if evErr != nil {
			gotCancelErr = true
		}
	}
	if !gotCancelErr {
		t.Fatal("expected error from Cancel on stopped runtime")
	}
}
