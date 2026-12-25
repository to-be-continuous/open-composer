package webui_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/to-be-continuous/open-composer/internal/actor"
	"github.com/to-be-continuous/open-composer/internal/agents"
	"github.com/to-be-continuous/open-composer/internal/proxmoxmcp"
	"github.com/to-be-continuous/open-composer/internal/webui"
)

var uiNodeSeq atomic.Uint64

type httpResult struct {
	statusCode int
	header     http.Header
	body       []byte
}

func newTestUIServer(tb testing.TB, proxmoxCfg proxmoxmcp.Config) (*httptest.Server, *actor.Runtime) {
	tb.Helper()

	rt, err := actor.Start(tb.Context(), actor.Options{
		NodeName:      fmt.Sprintf("webui-%d@localhost", uiNodeSeq.Add(1)),
		Backends:      agents.NewDefaultBackends(agents.Endpoints{}, nil),
		ProxmoxMCP:    proxmoxCfg,
		DisableLogger: true,
	})
	if err != nil {
		tb.Fatalf("actor.Start error: %v", err)
	}
	tb.Cleanup(rt.Stop)

	ui, err := webui.New(rt)
	if err != nil {
		tb.Fatalf("webui.New error: %v", err)
	}
	mux := http.NewServeMux()
	ui.Mount(mux)

	ts := httptest.NewServer(mux)
	tb.Cleanup(ts.Close)
	return ts, rt
}

func startMockProxmoxForUI(t *testing.T) mcp.Transport {
	t.Helper()

	srvTransport, clientTransport := mcp.NewInMemoryTransports()
	srv := mcp.NewServer(&mcp.Implementation{Name: "proxmox-ui-mock", Version: "0.1.0"}, nil)
	srv.AddTool(&mcp.Tool{
		Name:        "proxmox_list_nodes",
		Description: "List Proxmox nodes",
		InputSchema: map[string]any{"type": "object"},
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "pve1: online"}},
		}, nil
	})
	srv.AddTool(&mcp.Tool{
		Name:        "proxmox_fail",
		Description: "Simulate a tool failure",
		InputSchema: map[string]any{"type": "object"},
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			IsError: true,
			Content: []mcp.Content{&mcp.TextContent{Text: "node unreachable"}},
		}, nil
	})
	session, err := srv.Connect(t.Context(), srvTransport, nil)
	if err != nil {
		t.Fatalf("connect mock mcp: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := session.Close(); closeErr != nil {
			t.Errorf("close mock mcp: %v", closeErr)
		}
	})
	return clientTransport
}

func fetchHTTP(tb testing.TB, client *http.Client, req *http.Request) httpResult {
	tb.Helper()

	resp, err := client.Do(req)
	if err != nil {
		tb.Fatalf("HTTP %s %s error: %v", req.Method, req.URL, err)
	}
	if resp == nil {
		tb.Fatalf("HTTP %s %s returned nil response", req.Method, req.URL)
	}
	body, err := io.ReadAll(resp.Body)
	if closeErr := resp.Body.Close(); closeErr != nil {
		tb.Fatalf("close body: %v", closeErr)
	}
	if err != nil {
		tb.Fatalf("read body: %v", err)
	}
	return httpResult{
		statusCode: resp.StatusCode,
		header:     resp.Header.Clone(),
		body:       body,
	}
}

func assertHTMLBudgetAndNoJS(tb testing.TB, res httpResult, cssBody []byte) {
	tb.Helper()

	total := len(res.body) + len(cssBody)
	if total > webui.MaxPageBytes {
		tb.Fatalf("page budget exceeded: HTML (%d B) + CSS (%d B) = %d B > %d B", len(res.body), len(cssBody), total, webui.MaxPageBytes)
	}

	if got := res.header.Get("Content-Security-Policy"); got != webui.StrictCSP {
		tb.Fatalf("CSP = %q, want %q", got, webui.StrictCSP)
	}
	if got := res.header.Get("X-Content-Type-Options"); got != "nosniff" {
		tb.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}

	lower := strings.ToLower(string(res.body))
	for _, forbidden := range []string{"<script", "onclick=", "onload=", "onerror=", "onsubmit=", "javascript:"} {
		if strings.Contains(lower, forbidden) {
			tb.Fatalf("HTML must not contain JS marker %q", forbidden)
		}
	}
}

func TestPagesEnforce48KBBudgetAndZeroJS(t *testing.T) {
	t.Parallel()

	ts, rt := newTestUIServer(t, proxmoxmcp.Config{
		Endpoint:  "in-memory://proxmox",
		Transport: startMockProxmoxForUI(t),
	})

	// Stress task history with 20 maximum-length multi-byte UTF-8 prompts and responses across ages.
	bigPrompt := strings.Repeat("é", 1800)
	bigResp := strings.Repeat("à", 1800)
	now := time.Now().UTC()
	ages := []time.Duration{10 * time.Second, 5 * time.Minute, 3 * time.Hour, 48 * time.Hour}
	for i := range 20 {
		if _, err := rt.RecordTask(t.Context(), actor.TaskRecord{
			ID:        fmt.Sprintf("stress-%02d", i),
			AgentID:   agents.IDAntigravity,
			Mode:      agents.ModeSkeleton,
			Prompt:    bigPrompt,
			Response:  bigResp,
			State:     "completed",
			CreatedAt: now.Add(-ages[i%len(ages)]),
		}); err != nil {
			t.Fatalf("RecordTask %d: %v", i, err)
		}
	}

	client := &http.Client{Timeout: 5 * time.Second}
	cssReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+"/assets/app.css", nil)
	if err != nil {
		t.Fatalf("css request: %v", err)
	}
	cssRes := fetchHTTP(t, client, cssReq)
	if cssRes.statusCode != http.StatusOK || len(cssRes.body) == 0 {
		t.Fatalf("unexpected CSS response: status=%d len=%d", cssRes.statusCode, len(cssRes.body))
	}

	for _, path := range []string{"/", "/?agent=mistral", "/?view=history", "/?task=stress-19", "/agents", "/system", "/proxmox"} {
		req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+path, nil)
		if reqErr != nil {
			t.Fatalf("request %s: %v", path, reqErr)
		}
		res := fetchHTTP(t, client, req)
		if res.statusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", path, res.statusCode)
		}
		assertHTMLBudgetAndNoJS(t, res, cssRes.body)
		t.Logf("GET %-18s HTML=%5d B + CSS=%5d B = %5d B / %d B", path, len(res.body), len(cssRes.body), len(res.body)+len(cssRes.body), webui.MaxPageBytes)
	}
}

func TestComposeAndProxmoxForms(t *testing.T) {
	t.Parallel()

	ts, _ := newTestUIServer(t, proxmoxmcp.Config{
		Endpoint:  "in-memory://proxmox",
		Transport: startMockProxmoxForUI(t),
	})

	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	cssReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+"/assets/app.css", nil)
	if err != nil {
		t.Fatalf("css req: %v", err)
	}
	cssRes := fetchHTTP(t, client, cssReq)

	// Valid POST /compose redirects to /?task=...
	form := url.Values{"agent": {"pi"}, "prompt": {"Summarize cluster nodes"}}
	postReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/compose", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("compose req: %v", err)
	}
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postRes := fetchHTTP(t, client, postReq)
	if postRes.statusCode != http.StatusSeeOther {
		t.Fatalf("POST /compose status = %d, want 303", postRes.statusCode)
	}
	location := postRes.header.Get("Location")
	if !strings.HasPrefix(location, "/?task=") {
		t.Fatalf("unexpected redirect location: %q", location)
	}

	// Follow redirect and verify flash + task output stay within budget.
	homeReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+location, nil)
	if err != nil {
		t.Fatalf("home req: %v", err)
	}
	homeRes := fetchHTTP(t, client, homeReq)
	assertHTMLBudgetAndNoJS(t, homeRes, cssRes.body)
	if !strings.Contains(string(homeRes.body), "Summarize cluster nodes") {
		t.Fatal("expected dispatched task prompt on home page")
	}

	// Invalid POST /compose (unknown agent and empty prompt) returns 400 and stays within budget.
	for _, badForm := range []url.Values{
		{"agent": {"invalid"}, "prompt": {"hello"}},
		{"agent": {"mistral"}, "prompt": {"   "}},
	} {
		badReq, badErr := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/compose", strings.NewReader(badForm.Encode()))
		if badErr != nil {
			t.Fatalf("bad compose req: %v", badErr)
		}
		badReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		badRes := fetchHTTP(t, client, badReq)
		if badRes.statusCode != http.StatusBadRequest {
			t.Fatalf("invalid POST /compose status = %d, want 400", badRes.statusCode)
		}
		assertHTMLBudgetAndNoJS(t, badRes, cssRes.body)
	}

	// Valid POST /proxmox/call renders tool result within budget (empty args + explicit JSON).
	for _, argsJSON := range []string{"", "null", "{}"} {
		pxForm := url.Values{"tool": {"proxmox_list_nodes"}, "args_json": {argsJSON}}
		pxReq, pxErr := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/proxmox/call", strings.NewReader(pxForm.Encode()))
		if pxErr != nil {
			t.Fatalf("proxmox call req: %v", pxErr)
		}
		pxReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		pxRes := fetchHTTP(t, client, pxReq)
		if pxRes.statusCode != http.StatusOK {
			t.Fatalf("POST /proxmox/call(%q) status = %d, want 200", argsJSON, pxRes.statusCode)
		}
		assertHTMLBudgetAndNoJS(t, pxRes, cssRes.body)
		if !strings.Contains(string(pxRes.body), "pve1: online") {
			t.Fatal("expected Proxmox tool output in HTML response")
		}
	}

	// Failing Proxmox tool returns 502 within budget.
	failPxForm := url.Values{"tool": {"proxmox_fail"}, "args_json": {"{}"}}
	failPxReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/proxmox/call", strings.NewReader(failPxForm.Encode()))
	if err != nil {
		t.Fatalf("fail proxmox req: %v", err)
	}
	failPxReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	failPxRes := fetchHTTP(t, client, failPxReq)
	if failPxRes.statusCode != http.StatusBadGateway {
		t.Fatalf("failing POST /proxmox/call status = %d, want 502", failPxRes.statusCode)
	}
	assertHTMLBudgetAndNoJS(t, failPxRes, cssRes.body)

	// Invalid JSON arguments and empty tool name return 400.
	for _, badPxForm := range []url.Values{
		{"tool": {"proxmox_list_nodes"}, "args_json": {"{bad"}},
		{"tool": {"  "}, "args_json": {"{}"}},
	} {
		badPxReq, badErr := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/proxmox/call", strings.NewReader(badPxForm.Encode()))
		if badErr != nil {
			t.Fatalf("bad proxmox req: %v", badErr)
		}
		badPxReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		badPxRes := fetchHTTP(t, client, badPxReq)
		if badPxRes.statusCode != http.StatusBadRequest {
			t.Fatalf("invalid POST /proxmox/call status = %d, want 400", badPxRes.statusCode)
		}
		assertHTMLBudgetAndNoJS(t, badPxRes, cssRes.body)
	}
}

func TestHandlerRuntimeStoppedAndOversizedBody(t *testing.T) {
	t.Parallel()

	ts, rt := newTestUIServer(t, proxmoxmcp.Config{})
	client := &http.Client{Timeout: 5 * time.Second}

	// Oversized form bodies (> 16 KB) return 400 on both POST handlers.
	oversized := strings.Repeat("x", 20*1024)
	for _, path := range []string{"/compose", "/proxmox/call"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+path, strings.NewReader("prompt="+oversized))
		if err != nil {
			t.Fatalf("oversized req %s: %v", path, err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res := fetchHTTP(t, client, req)
		if res.statusCode != http.StatusBadRequest {
			t.Fatalf("oversized POST %s status = %d, want 400", path, res.statusCode)
		}
	}

	// Unconfigured Proxmox call returns 400 cleanly.
	unconfForm := url.Values{"tool": {"proxmox_list_nodes"}}
	unconfReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/proxmox/call", strings.NewReader(unconfForm.Encode()))
	if err != nil {
		t.Fatalf("unconfigured proxmox req: %v", err)
	}
	unconfReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	unconfRes := fetchHTTP(t, client, unconfReq)
	if unconfRes.statusCode != http.StatusBadRequest {
		t.Fatalf("unconfigured POST /proxmox/call status = %d, want 400", unconfRes.statusCode)
	}

	// Once the Ergo runtime stops, all routes degrade gracefully with 500 instead of panicking.
	rt.Stop()
	for _, path := range []string{"/", "/agents", "/system", "/proxmox"} {
		req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+path, nil)
		if reqErr != nil {
			t.Fatalf("stopped GET %s: %v", path, reqErr)
		}
		res := fetchHTTP(t, client, req)
		if res.statusCode != http.StatusInternalServerError {
			t.Fatalf("stopped GET %s status = %d, want 500", path, res.statusCode)
		}
	}

	composeForm := url.Values{"agent": {"pi"}, "prompt": {"hello"}}
	composeReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/compose", strings.NewReader(composeForm.Encode()))
	if err != nil {
		t.Fatalf("stopped POST /compose: %v", err)
	}
	composeReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if res := fetchHTTP(t, client, composeReq); res.statusCode != http.StatusInternalServerError {
		t.Fatalf("stopped POST /compose status = %d, want 500", res.statusCode)
	}

	pxReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/proxmox/call", strings.NewReader(unconfForm.Encode()))
	if err != nil {
		t.Fatalf("stopped POST /proxmox/call: %v", err)
	}
	pxReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if res := fetchHTTP(t, client, pxReq); res.statusCode != http.StatusInternalServerError {
		t.Fatalf("stopped POST /proxmox/call status = %d, want 500", res.statusCode)
	}
}

func FuzzComposeAndBudget(f *testing.F) {
	f.Add("antigravity", "List VMs")
	f.Add("mistral", "<script>alert(1)</script>")
	f.Add("pi", strings.Repeat("Z", 5000))

	ts, _ := newTestUIServer(f, proxmoxmcp.Config{})
	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	cssReq, err := http.NewRequestWithContext(f.Context(), http.MethodGet, ts.URL+"/assets/app.css", nil)
	if err != nil {
		f.Fatalf("css req: %v", err)
	}
	cssRes := fetchHTTP(f, client, cssReq)

	f.Fuzz(func(t *testing.T, agent, prompt string) {
		form := url.Values{"agent": {agent}, "prompt": {prompt}}
		req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/compose", strings.NewReader(form.Encode()))
		if reqErr != nil {
			t.Fatalf("new request: %v", reqErr)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res := fetchHTTP(t, client, req)
		if res.statusCode == http.StatusSeeOther {
			return
		}
		assertHTMLBudgetAndNoJS(t, res, cssRes.body)
	})
}
