// Package webui serves the Pi-Web-inspired HTML+CSS-only web interface within a strict 48 KB page budget.
package webui

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/to-be-continuous/open-composer/internal/actor"
	"github.com/to-be-continuous/open-composer/internal/agents"
	"github.com/to-be-continuous/open-composer/internal/proxmoxmcp"
)

const (
	// MaxPageBytes enforces the 48 KB combined HTML + CSS transfer budget per page.
	MaxPageBytes = 48_000

	maxFormBodyBytes    = 16 * 1024
	maxHomeTasks        = 12
	maxSidebarPerAgent  = 5
	maxPromptPreview    = 160
	maxResponsePreview  = 400
	maxToolOutputRender = 4096

	// StrictCSP forbids all script execution, enforcing the HTML+CSS-only contract.
	StrictCSP = "default-src 'none'; style-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
)

// ErrPageBudgetExceeded indicates that rendered HTML plus CSS exceeded MaxPageBytes.
var ErrPageBudgetExceeded = errors.New("rendered page exceeds 48 KB budget")

//go:embed templates/*.html assets/app.css
var contentFS embed.FS

// Handler renders HTML+CSS pages backed by the Ergo actor runtime.
type Handler struct {
	runtime     *actor.Runtime
	appCSS      []byte
	homeTmpl    *template.Template
	agentsTmpl  *template.Template
	systemTmpl  *template.Template
	proxmoxTmpl *template.Template
}

type taskView struct {
	ID              string
	AgentID         agents.ID
	Mode            agents.Mode
	State           string
	RemoteTaskID    string
	CreatedAt       string
	Age             string
	PromptPreview   string
	ResponsePreview string
}

type agentTaskGroup struct {
	Agent      agents.Info
	Tasks      []taskView
	ExtraCount int
}

type actorView struct {
	Name        string
	Role        string
	Description string
}

type pageData struct {
	Title         string
	ActiveNav     string
	Healthy       bool
	CSSBytes      int
	TotalTasks    int
	Agents        []agents.Info
	Groups        []agentTaskGroup
	Actors        []actorView
	Tasks         []taskView
	ActiveTask    *taskView
	ShowHistory   bool
	Proxmox       proxmoxmcp.Status
	SelectedAgent string
	PromptInput   string
	HighlightTask string
	ErrorMessage  string
	FlashMessage  string
	CalledTool    string
	ArgsInput     string
	ToolOutput    string
}

// New compiles the embedded HTML templates and CSS stylesheet.
func New(runtime *actor.Runtime) (*Handler, error) {
	cssBytes, err := contentFS.ReadFile("assets/app.css")
	if err != nil {
		return nil, fmt.Errorf("read embedded app.css: %w", err)
	}

	homeTmpl, err := parsePage("templates/home.html")
	if err != nil {
		return nil, err
	}
	agentsTmpl, err := parsePage("templates/agents.html")
	if err != nil {
		return nil, err
	}
	systemTmpl, err := parsePage("templates/system.html")
	if err != nil {
		return nil, err
	}
	proxmoxTmpl, err := parsePage("templates/proxmox.html")
	if err != nil {
		return nil, err
	}

	return &Handler{
		runtime:     runtime,
		appCSS:      cssBytes,
		homeTmpl:    homeTmpl,
		agentsTmpl:  agentsTmpl,
		systemTmpl:  systemTmpl,
		proxmoxTmpl: proxmoxTmpl,
	}, nil
}

// Mount registers all HTML+CSS routes with CSRF protection on POST forms.
func (h *Handler) Mount(mux *http.ServeMux) {
	uiMux := http.NewServeMux()
	uiMux.HandleFunc("GET /{$}", h.handleHome)
	uiMux.HandleFunc("POST /compose", h.handleCompose)
	uiMux.HandleFunc("GET /agents", h.handleAgents)
	uiMux.HandleFunc("GET /system", h.handleSystem)
	uiMux.HandleFunc("GET /proxmox", h.handleProxmox)
	uiMux.HandleFunc("POST /proxmox/call", h.handleProxmoxCall)
	uiMux.HandleFunc("GET /assets/app.css", h.handleCSS)

	csrf := http.NewCrossOriginProtection()
	mux.Handle("/", csrf.Handler(uiMux))
}

func parsePage(pagePath string) (*template.Template, error) {
	tmpl, err := template.ParseFS(contentFS, "templates/layout.html", pagePath)
	if err != nil {
		return nil, fmt.Errorf("parse template %s: %w", pagePath, err)
	}
	return tmpl, nil
}

func (h *Handler) handleCSS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(h.appCSS); err != nil {
		return
	}
}

func (h *Handler) handleHome(w http.ResponseWriter, r *http.Request) {
	data, err := h.loadShellData(r, "Composer", "home")
	if err != nil {
		http.Error(w, "failed to load dashboard", http.StatusInternalServerError)
		return
	}

	if rawAgent := strings.TrimSpace(r.URL.Query().Get("agent")); rawAgent != "" {
		if parsed, parseErr := agents.ParseID(rawAgent); parseErr == nil {
			data.SelectedAgent = string(parsed)
		}
	}

	if r.URL.Query().Get("view") == "history" {
		data.Title = "History"
		data.ActiveNav = "history"
		data.ShowHistory = true
		h.writePage(w, http.StatusOK, h.homeTmpl, data)
		return
	}

	highlight := strings.TrimSpace(r.URL.Query().Get("task"))
	if highlight != "" {
		if rec, found, getErr := h.runtime.GetTask(r.Context(), highlight); getErr == nil && found {
			view := toTaskView(rec, time.Now().UTC())
			data.ActiveTask = &view
			data.HighlightTask = rec.ID
			data.SelectedAgent = string(rec.AgentID)
			data.FlashMessage = "Task dispatched through Ergo and unified A2A: " + rec.ID
		}
	}

	h.writePage(w, http.StatusOK, h.homeTmpl, data)
}

func (h *Handler) handleCompose(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBodyBytes)
	if err := r.ParseForm(); err != nil {
		h.renderHomeError(w, r, http.StatusBadRequest, "", "", "Invalid form payload.")
		return
	}

	rawAgent := r.PostFormValue("agent")
	rawPrompt := r.PostFormValue("prompt")

	agentID, err := agents.ParseID(rawAgent)
	if err != nil {
		h.renderHomeError(w, r, http.StatusBadRequest, rawAgent, rawPrompt, "Select a valid agent: antigravity, mistral, or pi.")
		return
	}

	prompt, err := agents.ValidatePrompt(rawPrompt)
	if err != nil {
		h.renderHomeError(w, r, http.StatusBadRequest, string(agentID), rawPrompt, err.Error())
		return
	}

	resp, err := h.runtime.InvokeAgent(r.Context(), agents.InvokeRequest{
		AgentID: agentID,
		Prompt:  prompt,
	})
	if err != nil {
		h.renderHomeError(w, r, http.StatusBadGateway, string(agentID), prompt, "Agent invocation failed: "+err.Error())
		return
	}

	rec, err := h.runtime.RecordTask(r.Context(), actor.TaskRecord{
		AgentID:      resp.AgentID,
		Mode:         resp.Mode,
		Prompt:       prompt,
		Response:     resp.Text,
		State:        "completed",
		RemoteTaskID: resp.RemoteTaskID,
		CreatedAt:    time.Now().UTC(),
	})
	if err != nil {
		h.renderHomeError(w, r, http.StatusInternalServerError, string(agentID), prompt, "Failed to record task.")
		return
	}

	http.Redirect(w, r, "/?task="+url.QueryEscape(rec.ID), http.StatusSeeOther)
}

func (h *Handler) handleAgents(w http.ResponseWriter, r *http.Request) {
	data, err := h.loadShellData(r, "Agents", "agents")
	if err != nil {
		http.Error(w, "failed to load agents", http.StatusInternalServerError)
		return
	}
	h.writePage(w, http.StatusOK, h.agentsTmpl, data)
}

func (h *Handler) handleSystem(w http.ResponseWriter, r *http.Request) {
	data, err := h.loadShellData(r, "System", "system")
	if err != nil {
		http.Error(w, "failed to load system status", http.StatusInternalServerError)
		return
	}
	h.writePage(w, http.StatusOK, h.systemTmpl, data)
}

func (h *Handler) handleProxmox(w http.ResponseWriter, r *http.Request) {
	data, err := h.loadShellData(r, "Tools", "proxmox")
	if err != nil {
		http.Error(w, "failed to query proxmox bridge", http.StatusInternalServerError)
		return
	}
	h.writePage(w, http.StatusOK, h.proxmoxTmpl, data)
}

func (h *Handler) handleProxmoxCall(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBodyBytes)
	if err := r.ParseForm(); err != nil {
		h.renderProxmoxState(w, r, http.StatusBadRequest, "", "", "", "Invalid form payload.")
		return
	}

	toolName := strings.TrimSpace(r.PostFormValue("tool"))
	argsRaw := strings.TrimSpace(r.PostFormValue("args_json"))
	args, err := parseToolArgs(argsRaw)
	if err != nil {
		h.renderProxmoxState(w, r, http.StatusBadRequest, toolName, argsRaw, "", err.Error())
		return
	}

	output, err := h.runtime.CallProxmoxTool(r.Context(), toolName, args)
	if err != nil {
		code := http.StatusBadGateway
		if errors.Is(err, proxmoxmcp.ErrNotConfigured) || errors.Is(err, proxmoxmcp.ErrEmptyToolName) {
			code = http.StatusBadRequest
		}
		h.renderProxmoxState(w, r, code, toolName, argsRaw, "", err.Error())
		return
	}

	h.renderProxmoxState(w, r, http.StatusOK, toolName, argsRaw, truncateUTF8(output, maxToolOutputRender), "")
}

func (h *Handler) renderProxmoxState(w http.ResponseWriter, r *http.Request, statusCode int, toolName, argsRaw, output, errMsg string) {
	data, err := h.loadShellData(r, "Tools", "proxmox")
	if err != nil {
		http.Error(w, "failed to query proxmox bridge", http.StatusInternalServerError)
		return
	}

	data.CalledTool = toolName
	data.ArgsInput = argsRaw
	data.ToolOutput = output
	data.ErrorMessage = errMsg
	h.writePage(w, statusCode, h.proxmoxTmpl, data)
}

func (h *Handler) loadShellData(r *http.Request, title, activeNav string) (pageData, error) {
	agentInfos, err := h.runtime.ListAgents(r.Context())
	if err != nil {
		return pageData{}, fmt.Errorf("list agents: %w", err)
	}
	tasks, err := h.runtime.ListTasks(r.Context(), maxHomeTasks)
	if err != nil {
		return pageData{}, fmt.Errorf("list tasks: %w", err)
	}
	proxmoxStatus, err := h.runtime.ProxmoxStatus(r.Context())
	if err != nil {
		return pageData{}, fmt.Errorf("proxmox status: %w", err)
	}

	now := time.Now().UTC()
	views := make([]taskView, 0, len(tasks))
	for _, rec := range tasks {
		views = append(views, toTaskView(rec, now))
	}

	return pageData{
		Title:         title,
		ActiveNav:     activeNav,
		Healthy:       h.runtime.Healthy(),
		CSSBytes:      len(h.appCSS),
		TotalTasks:    len(views),
		Agents:        agentInfos,
		Groups:        groupTasksByAgent(agentInfos, views),
		Actors:        supervisedActors(),
		Tasks:         views,
		Proxmox:       proxmoxStatus,
		SelectedAgent: string(agents.IDAntigravity),
	}, nil
}

func (h *Handler) renderHomeError(w http.ResponseWriter, r *http.Request, statusCode int, selectedAgent, promptInput, errMsg string) {
	data, err := h.loadShellData(r, "Composer", "home")
	if err != nil {
		http.Error(w, "failed to load dashboard", http.StatusInternalServerError)
		return
	}
	if selectedAgent != "" {
		data.SelectedAgent = selectedAgent
	}
	data.PromptInput = truncateUTF8(promptInput, maxPromptPreview)
	data.ErrorMessage = errMsg
	h.writePage(w, statusCode, h.homeTmpl, data)
}

func (h *Handler) writePage(w http.ResponseWriter, statusCode int, tmpl *template.Template, data pageData) {
	rendered, err := h.renderWithinBudget(tmpl, data)
	if err != nil {
		http.Error(w, "failed to render page within budget", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", StrictCSP)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(statusCode)
	if _, err := w.Write(rendered); err != nil {
		return
	}
}

func (h *Handler) renderWithinBudget(tmpl *template.Template, data pageData) ([]byte, error) {
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "layout.html", data); err != nil {
		return nil, fmt.Errorf("execute html template: %w", err)
	}
	totalBytes := buf.Len() + len(h.appCSS)
	if totalBytes > MaxPageBytes {
		return nil, fmt.Errorf("%w (%d > %d)", ErrPageBudgetExceeded, totalBytes, MaxPageBytes)
	}
	return buf.Bytes(), nil
}

func toTaskView(rec actor.TaskRecord, now time.Time) taskView {
	return taskView{
		ID:              rec.ID,
		AgentID:         rec.AgentID,
		Mode:            rec.Mode,
		State:           rec.State,
		RemoteTaskID:    rec.RemoteTaskID,
		CreatedAt:       rec.CreatedAt.UTC().Format(time.RFC3339),
		Age:             formatShortAge(now.Sub(rec.CreatedAt)),
		PromptPreview:   truncateUTF8(rec.Prompt, maxPromptPreview),
		ResponsePreview: truncateUTF8(rec.Response, maxResponsePreview),
	}
}

func groupTasksByAgent(agentInfos []agents.Info, views []taskView) []agentTaskGroup {
	byAgent := make(map[agents.ID][]taskView, len(agentInfos))
	for _, view := range views {
		byAgent[view.AgentID] = append(byAgent[view.AgentID], view)
	}

	groups := make([]agentTaskGroup, 0, len(agentInfos))
	for _, info := range agentInfos {
		list := byAgent[info.ID]
		extra := 0
		if len(list) > maxSidebarPerAgent {
			extra = len(list) - maxSidebarPerAgent
			list = list[:maxSidebarPerAgent]
		}
		groups = append(groups, agentTaskGroup{
			Agent:      info,
			Tasks:      list,
			ExtraCount: extra,
		})
	}
	return groups
}

func supervisedActors() []actorView {
	return []actorView{
		{
			Name:        string(actor.SupervisorName),
			Role:        "act.Supervisor (OneForOne)",
			Description: "Root OTP supervisor restarting transient worker actors on failure.",
		},
		{
			Name:        string(actor.AgentRegistryName),
			Role:        "act.Actor",
			Description: "Routes unified A2A requests across Antigravity, Mistral, and Pi SDKs.",
		},
		{
			Name:        string(actor.TaskStoreName),
			Role:        "act.Actor",
			Description: "Owns bounded task history in actor state with zero lock contention.",
		},
		{
			Name:        string(actor.ProxmoxMCPName),
			Role:        "act.Actor",
			Description: "Maintains the Streamable HTTP MCP client session to external Proxmox MCP.",
		},
	}
}

func formatShortAge(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func parseToolArgs(raw string) (map[string]any, error) {
	if raw == "" {
		return map[string]any{}, nil
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		return nil, fmt.Errorf("invalid JSON arguments object: %w", err)
	}
	if args == nil {
		return map[string]any{}, nil
	}
	return args, nil
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 3 {
		return s[:maxBytes]
	}
	cut := maxBytes - 3
	for cut > 0 && (s[cut]&0xc0) == 0x80 {
		cut--
	}
	return s[:cut] + "..."
}
