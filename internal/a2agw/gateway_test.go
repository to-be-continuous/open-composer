package a2agw_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

	"github.com/to-be-continuous/open-composer/internal/a2agw"
	"github.com/to-be-continuous/open-composer/internal/actor"
	"github.com/to-be-continuous/open-composer/internal/agents"
)

var gwNodeSeq atomic.Uint64

func TestGatewayAgentCardsAndJSONRPC(t *testing.T) {
	t.Parallel()

	rt, err := actor.Start(t.Context(), actor.Options{
		NodeName:      fmt.Sprintf("a2agw-%d@localhost", gwNodeSeq.Add(1)),
		Backends:      agents.NewDefaultBackends(agents.Endpoints{}, nil),
		DisableLogger: true,
	})
	if err != nil {
		t.Fatalf("actor.Start error: %v", err)
	}
	t.Cleanup(rt.Stop)

	mux := http.NewServeMux()
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	gw, err := a2agw.New(t.Context(), rt, ts.URL)
	if err != nil {
		t.Fatalf("a2agw.New error: %v", err)
	}
	gw.Mount(mux)

	httpClient := &http.Client{Timeout: 5 * time.Second}

	// 1. Fetch unified /.well-known/agent-card.json.
	card := fetchAgentCard(t, httpClient, ts.URL+a2asrv.WellKnownAgentCardPath)
	if card.Name != "open-composer" || len(card.Skills) < 4 {
		t.Fatalf("unexpected unified AgentCard: %+v", card)
	}

	// 2. Fetch per-agent AgentCards and verify 404 on unknown agent.
	for _, id := range []agents.ID{agents.IDAntigravity, agents.IDMistral, agents.IDPi} {
		agentCard := fetchAgentCard(t, httpClient, fmt.Sprintf("%s/agents/%s/.well-known/agent-card.json", ts.URL, id))
		if agentCard.Name != "open-composer:"+string(id) {
			t.Fatalf("agent card name = %q, want open-composer:%s", agentCard.Name, id)
		}
	}

	req404, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+"/agents/unknown/.well-known/agent-card.json", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp404, err := httpClient.Do(req404)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	if resp404 == nil {
		t.Fatal("nil http response for unknown agent card")
	}
	if closeErr := resp404.Body.Close(); closeErr != nil {
		t.Fatalf("close body: %v", closeErr)
	}
	if resp404.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown agent card status = %d, want 404", resp404.StatusCode)
	}

	// 3. Send A2A JSON-RPC messages using the official a2aclient.
	client, err := a2aclient.NewFromCard(t.Context(), card, a2aclient.WithJSONRPCTransport(httpClient))
	if err != nil {
		t.Fatalf("a2aclient.NewFromCard error: %v", err)
	}

	// Default agent (no metadata -> routes to antigravity).
	defaultMsg := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Audit repository"))
	defaultRes, err := client.SendMessage(t.Context(), &a2a.SendMessageRequest{Message: defaultMsg})
	if err != nil {
		t.Fatalf("SendMessage default error: %v", err)
	}
	defaultTask, ok := defaultRes.(*a2a.Task)
	if !ok || defaultTask.Status.State != a2a.TaskStateCompleted {
		t.Fatalf("unexpected default task: %#v", defaultRes)
	}

	// Explicit request metadata targeting mistral.
	msg := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Plan Proxmox backup"))
	res, err := client.SendMessage(t.Context(), &a2a.SendMessageRequest{
		Message:  msg,
		Metadata: map[string]any{"agent": "mistral"},
	})
	if err != nil {
		t.Fatalf("SendMessage mistral error: %v", err)
	}
	task, ok := res.(*a2a.Task)
	if !ok || task.Status.State != a2a.TaskStateCompleted {
		t.Fatalf("expected completed *a2a.Task, got %#v", res)
	}
	if len(task.Artifacts) == 0 || !strings.Contains(task.Artifacts[0].Parts[0].Text(), "Mistral") {
		t.Fatalf("unexpected task artifacts: %+v", task.Artifacts)
	}

	// Message metadata targeting pi.
	piMsg := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Run diagnostics"))
	piMsg.Metadata = map[string]any{"agent": "pi"}
	piRes, err := client.SendMessage(t.Context(), &a2a.SendMessageRequest{Message: piMsg})
	if err != nil {
		t.Fatalf("SendMessage pi error: %v", err)
	}
	if piTask, isTask := piRes.(*a2a.Task); !isTask || piTask.Status.State != a2a.TaskStateCompleted {
		t.Fatalf("expected completed pi task, got %#v", piRes)
	}

	// Invalid agent metadata produces a failed A2A task.
	badMsg := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Hello"))
	badMsg.Metadata = map[string]any{"agent": "nonexistent"}
	badRes, err := client.SendMessage(t.Context(), &a2a.SendMessageRequest{Message: badMsg})
	if err != nil {
		t.Fatalf("SendMessage bad agent error: %v", err)
	}
	if badTask, isTask := badRes.(*a2a.Task); !isTask || badTask.Status.State != a2a.TaskStateFailed {
		t.Fatalf("expected failed task for unknown agent, got %#v", badRes)
	}

	// Empty prompt produces a failed A2A task.
	emptyMsg := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("   "))
	emptyRes, err := client.SendMessage(t.Context(), &a2a.SendMessageRequest{Message: emptyMsg})
	if err != nil {
		t.Fatalf("SendMessage empty prompt error: %v", err)
	}
	if emptyTask, isTask := emptyRes.(*a2a.Task); !isTask || emptyTask.Status.State != a2a.TaskStateFailed {
		t.Fatalf("expected failed task for empty prompt, got %#v", emptyRes)
	}

	// Verify completed tasks were persisted in Ergo task_store.
	stored, err := rt.ListTasks(t.Context(), 10)
	if err != nil || len(stored) < 3 {
		t.Fatalf("expected >= 3 stored tasks in Ergo actor, got len=%d err=%v", len(stored), err)
	}

	// Verify 500 on agent card after runtime stops.
	rt.Stop()
	req500, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+"/agents/pi/.well-known/agent-card.json", nil)
	if err != nil {
		t.Fatalf("new request 500: %v", err)
	}
	resp500, err := httpClient.Do(req500)
	if err != nil {
		t.Fatalf("do request 500: %v", err)
	}
	if resp500 == nil {
		t.Fatal("nil http response for stopped runtime")
	}
	if closeErr := resp500.Body.Close(); closeErr != nil {
		t.Fatalf("close body: %v", closeErr)
	}
	if resp500.StatusCode != http.StatusInternalServerError {
		t.Fatalf("stopped runtime agent card status = %d, want 500", resp500.StatusCode)
	}
}

func fetchAgentCard(t *testing.T, client *http.Client, endpoint string) *a2a.AgentCard {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, endpoint, nil)
	if err != nil {
		t.Fatalf("new request %s: %v", endpoint, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s error: %v", endpoint, err)
	}
	if resp == nil {
		t.Fatalf("GET %s returned nil response", endpoint)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Errorf("close body: %v", closeErr)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", endpoint, resp.StatusCode)
	}

	var card a2a.AgentCard
	if err := json.NewDecoder(resp.Body).Decode(&card); err != nil {
		t.Fatalf("decode AgentCard from %s: %v", endpoint, err)
	}
	return &card
}
