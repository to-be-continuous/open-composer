package agents_test

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

	"github.com/to-be-continuous/open-composer/internal/agents"
)

func TestParseIDAndValidatePrompt(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		raw  string
		want agents.ID
	}{
		{"antigravity", agents.IDAntigravity},
		{"  MISTRAL ", agents.IDMistral},
		{"Pi", agents.IDPi},
	} {
		got, err := agents.ParseID(tc.raw)
		if err != nil {
			t.Fatalf("ParseID(%q) error = %v", tc.raw, err)
		}
		if got != tc.want {
			t.Fatalf("ParseID(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	if _, err := agents.ParseID("unknown"); !errors.Is(err, agents.ErrUnknownAgent) {
		t.Fatalf("ParseID(unknown) err = %v, want ErrUnknownAgent", err)
	}

	if _, err := agents.ValidatePrompt("   "); !errors.Is(err, agents.ErrEmptyPrompt) {
		t.Fatalf("ValidatePrompt empty err = %v, want ErrEmptyPrompt", err)
	}

	tooLong := strings.Repeat("a", agents.MaxPromptBytes+1)
	if _, err := agents.ValidatePrompt(tooLong); !errors.Is(err, agents.ErrPromptTooLong) {
		t.Fatalf("ValidatePrompt too long err = %v, want ErrPromptTooLong", err)
	}
}

func TestDefaultBackendsSkeletonMode(t *testing.T) {
	t.Parallel()

	backends := agents.NewDefaultBackends(agents.Endpoints{}, nil)
	if len(backends) != 3 {
		t.Fatalf("len(backends) = %d, want 3", len(backends))
	}

	for _, backend := range backends {
		info := backend.Info()
		if info.Mode != agents.ModeSkeleton {
			t.Fatalf("%s mode = %q, want skeleton", info.ID, info.Mode)
		}
		if len(info.Skills) == 0 {
			t.Fatalf("%s has no skills", info.ID)
		}

		card := backend.AgentCard("http://127.0.0.1:8080")
		if card == nil || len(card.SupportedInterfaces) == 0 {
			t.Fatalf("%s returned incomplete AgentCard", info.ID)
		}

		if _, err := backend.Invoke(t.Context(), agents.InvokeRequest{AgentID: backend.ID(), Prompt: "  "}); !errors.Is(err, agents.ErrEmptyPrompt) {
			t.Fatalf("%s Invoke empty err = %v, want ErrEmptyPrompt", info.ID, err)
		}

		resp, err := backend.Invoke(t.Context(), agents.InvokeRequest{
			AgentID: backend.ID(),
			Prompt:  "Inspect Proxmox cluster health",
		})
		if err != nil {
			t.Fatalf("%s Invoke error = %v", info.ID, err)
		}
		if resp.Mode != agents.ModeSkeleton || !strings.Contains(resp.Text, "skeleton") {
			t.Fatalf("%s unexpected skeleton response: %+v", info.ID, resp)
		}
	}
}

type fakeRemoteMode int

const (
	fakeArtifactMode fakeRemoteMode = iota
	fakeDirectMsgMode
	fakeStatusMsgMode
	fakeStateOnlyMode
)

type fakeRemoteExecutor struct {
	replyText string
	mode      fakeRemoteMode
}

func (f fakeRemoteExecutor) Execute(_ context.Context, execCtx *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		if f.mode == fakeDirectMsgMode {
			yield(a2a.NewMessage(a2a.MessageRoleAgent, a2a.NewTextPart(f.replyText)), nil)
			return
		}
		if !yield(a2a.NewSubmittedTask(execCtx, execCtx.Message), nil) {
			return
		}
		if !yield(a2a.NewStatusUpdateEvent(execCtx, a2a.TaskStateWorking, nil), nil) {
			return
		}
		switch f.mode {
		case fakeArtifactMode:
			if !yield(a2a.NewArtifactEvent(execCtx, a2a.NewTextPart(f.replyText)), nil) {
				return
			}
			yield(a2a.NewStatusUpdateEvent(execCtx, a2a.TaskStateCompleted, nil), nil)
		case fakeStatusMsgMode:
			msg := a2a.NewMessageForTask(a2a.MessageRoleAgent, execCtx, a2a.NewTextPart(f.replyText))
			yield(a2a.NewStatusUpdateEvent(execCtx, a2a.TaskStateCompleted, msg), nil)
		case fakeStateOnlyMode, fakeDirectMsgMode:
			yield(a2a.NewStatusUpdateEvent(execCtx, a2a.TaskStateCompleted, nil), nil)
		}
	}
}

func (f fakeRemoteExecutor) Cancel(_ context.Context, execCtx *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		yield(a2a.NewStatusUpdateEvent(execCtx, a2a.TaskStateCanceled, nil), nil)
	}
}

func TestSDKAdapterRemoteA2A(t *testing.T) {
	t.Parallel()

	taskServer := httptest.NewServer(a2asrv.NewJSONRPCHandler(a2asrv.NewHandler(fakeRemoteExecutor{
		replyText: "remote task answer",
		mode:      fakeArtifactMode,
	})))
	t.Cleanup(taskServer.Close)

	msgServer := httptest.NewServer(a2asrv.NewJSONRPCHandler(a2asrv.NewHandler(fakeRemoteExecutor{
		replyText: "remote direct message",
		mode:      fakeDirectMsgMode,
	})))
	t.Cleanup(msgServer.Close)

	statusMsgServer := httptest.NewServer(a2asrv.NewJSONRPCHandler(a2asrv.NewHandler(fakeRemoteExecutor{
		replyText: "remote status message",
		mode:      fakeStatusMsgMode,
	})))
	t.Cleanup(statusMsgServer.Close)

	stateOnlyServer := httptest.NewServer(a2asrv.NewJSONRPCHandler(a2asrv.NewHandler(fakeRemoteExecutor{
		mode: fakeStateOnlyMode,
	})))
	t.Cleanup(stateOnlyServer.Close)

	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	t.Cleanup(badServer.Close)

	httpClient := &http.Client{Timeout: 5 * time.Second}
	backends := agents.NewDefaultBackends(agents.Endpoints{
		Antigravity: taskServer.URL,
		Mistral:     msgServer.URL,
		Pi:          statusMsgServer.URL,
	}, httpClient)

	if info := backends[0].Info(); info.Mode != agents.ModeRemoteA2A {
		t.Fatalf("antigravity mode = %q, want remote-a2a", info.Mode)
	}

	taskResp, err := backends[0].Invoke(t.Context(), agents.InvokeRequest{
		AgentID: agents.IDAntigravity,
		Prompt:  "hello remote task",
	})
	if err != nil {
		t.Fatalf("remote task Invoke error = %v", err)
	}
	if taskResp.Mode != agents.ModeRemoteA2A || taskResp.Text != "remote task answer" || taskResp.RemoteTaskID == "" {
		t.Fatalf("unexpected remote task response: %+v", taskResp)
	}

	msgResp, err := backends[1].Invoke(t.Context(), agents.InvokeRequest{
		AgentID: agents.IDMistral,
		Prompt:  "hello remote message",
	})
	if err != nil {
		t.Fatalf("remote msg Invoke error = %v", err)
	}
	if msgResp.Mode != agents.ModeRemoteA2A || msgResp.Text != "remote direct message" {
		t.Fatalf("unexpected remote message response: %+v", msgResp)
	}

	statusResp, err := backends[2].Invoke(t.Context(), agents.InvokeRequest{
		AgentID: agents.IDPi,
		Prompt:  "hello status message",
	})
	if err != nil {
		t.Fatalf("remote status msg Invoke error = %v", err)
	}
	if statusResp.Text != "remote status message" {
		t.Fatalf("unexpected remote status response: %+v", statusResp)
	}

	extraBackends := agents.NewDefaultBackends(agents.Endpoints{
		Antigravity: stateOnlyServer.URL,
		Mistral:     badServer.URL,
	}, httpClient)

	stateResp, err := extraBackends[0].Invoke(t.Context(), agents.InvokeRequest{
		AgentID: agents.IDAntigravity,
		Prompt:  "hello state only",
	})
	if err != nil || stateResp.Text == "" {
		t.Fatalf("state-only Invoke = %+v, err=%v", stateResp, err)
	}

	if _, err := extraBackends[1].Invoke(t.Context(), agents.InvokeRequest{
		AgentID: agents.IDMistral,
		Prompt:  "hello down server",
	}); err == nil {
		t.Fatal("expected error from unreachable remote A2A server")
	}
}

func FuzzParseID(f *testing.F) {
	f.Add("antigravity")
	f.Add("MISTRAL")
	f.Add("pi")
	f.Add("other")

	f.Fuzz(func(t *testing.T, raw string) {
		id, err := agents.ParseID(raw)
		if err == nil {
			if id != agents.IDAntigravity && id != agents.IDMistral && id != agents.IDPi {
				t.Fatalf("unexpected valid ID %q", id)
			}
		}
	})
}

func FuzzValidatePrompt(f *testing.F) {
	f.Add("hello")
	f.Add("   ")
	f.Add(strings.Repeat("x", 5000))

	f.Fuzz(func(t *testing.T, raw string) {
		cleaned, err := agents.ValidatePrompt(raw)
		if err == nil && (cleaned == "" || len(cleaned) > agents.MaxPromptBytes) {
			t.Fatalf("invalid cleaned prompt len=%d", len(cleaned))
		}
	})
}
