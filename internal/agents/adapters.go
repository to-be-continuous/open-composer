package agents

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
)

const (
	defaultClientTimeout = 10 * time.Second
	agentCardVersion     = "0.1.0"
)

// Endpoints holds optional remote A2A JSON-RPC URLs for each built-in agent SDK.
type Endpoints struct {
	Antigravity string
	Mistral     string
	Pi          string
}

type adapterSpec struct {
	id          ID
	name        string
	sdk         string
	description string
	endpoint    string
	skills      []a2a.AgentSkill
}

// SDKAdapter bridges one agent SDK (Antigravity, Mistral, or Pi) to the unified A2A contract.
type SDKAdapter struct {
	spec       adapterSpec
	httpClient *http.Client
}

// NewDefaultBackends constructs the built-in Antigravity, Mistral, and Pi adapters.
func NewDefaultBackends(endpoints Endpoints, httpClient *http.Client) []Backend {
	client := httpClient
	if client == nil {
		client = &http.Client{Timeout: defaultClientTimeout}
	}

	return []Backend{
		newSDKAdapter(adapterSpec{
			id:          IDAntigravity,
			name:        "Antigravity",
			sdk:         "antigravity-sdk",
			description: "Unified A2A adapter for Google Antigravity coding agents.",
			endpoint:    strings.TrimSpace(endpoints.Antigravity),
			skills: []a2a.AgentSkill{
				{
					ID:          "antigravity-code",
					Name:        "Antigravity Coding Workflow",
					Description: "Delegate code editing, planning, and verification to Antigravity.",
					Tags:        []string{"antigravity", "coding", "a2a"},
				},
			},
		}, client),
		newSDKAdapter(adapterSpec{
			id:          IDMistral,
			name:        "Mistral",
			sdk:         "mistral-sdk",
			description: "Unified A2A adapter for Mistral and Vibe agent workflows.",
			endpoint:    strings.TrimSpace(endpoints.Mistral),
			skills: []a2a.AgentSkill{
				{
					ID:          "mistral-reason",
					Name:        "Mistral Agent Execution",
					Description: "Delegate reasoning and coding tasks to Mistral agents.",
					Tags:        []string{"mistral", "vibe", "a2a"},
				},
			},
		}, client),
		newSDKAdapter(adapterSpec{
			id:          IDPi,
			name:        "Pi",
			sdk:         "pi-sdk",
			description: "Unified A2A adapter for Pi lightweight coding agents.",
			endpoint:    strings.TrimSpace(endpoints.Pi),
			skills: []a2a.AgentSkill{
				{
					ID:          "pi-assist",
					Name:        "Pi Agent Session",
					Description: "Delegate interactive shell and coding sessions to Pi.",
					Tags:        []string{"pi", "coding", "a2a"},
				},
			},
		}, client),
	}
}

func newSDKAdapter(spec adapterSpec, httpClient *http.Client) *SDKAdapter {
	return &SDKAdapter{
		spec:       spec,
		httpClient: httpClient,
	}
}

// ID returns the canonical identifier of this adapter.
func (a *SDKAdapter) ID() ID {
	return a.spec.id
}

// Info returns a snapshot of the adapter metadata and mode.
func (a *SDKAdapter) Info() Info {
	mode := ModeSkeleton
	if a.spec.endpoint != "" {
		mode = ModeRemoteA2A
	}

	skillNames := make([]string, 0, len(a.spec.skills))
	for _, skill := range a.spec.skills {
		skillNames = append(skillNames, skill.Name)
	}

	return Info{
		ID:          a.spec.id,
		Name:        a.spec.name,
		SDK:         a.spec.sdk,
		Description: a.spec.description,
		Mode:        mode,
		Endpoint:    a.spec.endpoint,
		CardPath:    fmt.Sprintf("/agents/%s/.well-known/agent-card.json", a.spec.id),
		Skills:      slices.Clip(skillNames),
	}
}

// AgentCard builds the A2A AgentCard advertised for this adapter.
func (a *SDKAdapter) AgentCard(baseURL string) *a2a.AgentCard {
	rpcURL := strings.TrimRight(baseURL, "/") + "/a2a"
	if a.spec.endpoint != "" {
		rpcURL = a.spec.endpoint
	}

	return &a2a.AgentCard{
		Name:        "open-composer:" + string(a.spec.id),
		Description: a.spec.description,
		Version:     agentCardVersion,
		SupportedInterfaces: []*a2a.AgentInterface{
			a2a.NewAgentInterface(rpcURL, a2a.TransportProtocolJSONRPC),
		},
		Capabilities: a2a.AgentCapabilities{
			Streaming:         false,
			PushNotifications: false,
		},
		DefaultInputModes:  []string{"text/plain"},
		DefaultOutputModes: []string{"text/plain"},
		Skills:             slices.Clone(a.spec.skills),
	}
}

// Invoke executes a prompt locally in skeleton mode or forwards it to a remote A2A endpoint.
func (a *SDKAdapter) Invoke(ctx context.Context, req InvokeRequest) (InvokeResponse, error) {
	prompt, err := ValidatePrompt(req.Prompt)
	if err != nil {
		return InvokeResponse{}, err
	}

	if a.spec.endpoint == "" {
		return InvokeResponse{
			AgentID: a.spec.id,
			Mode:    ModeSkeleton,
			Text: fmt.Sprintf(
				"[%s/%s skeleton] Received A2A prompt (%d bytes). Configure OPEN_COMPOSER_%s_A2A_URL to forward live requests.",
				a.spec.name,
				a.spec.sdk,
				len(prompt),
				strings.ToUpper(string(a.spec.id)),
			),
		}, nil
	}

	return a.invokeRemoteA2A(ctx, prompt)
}

func (a *SDKAdapter) invokeRemoteA2A(ctx context.Context, prompt string) (InvokeResponse, error) {
	remoteCard := a.AgentCard(a.spec.endpoint)
	client, err := a2aclient.NewFromCard(ctx, remoteCard, a2aclient.WithJSONRPCTransport(a.httpClient))
	if err != nil {
		return InvokeResponse{}, fmt.Errorf("create %s a2a client: %w", a.spec.id, err)
	}

	msg := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(prompt))
	result, err := client.SendMessage(ctx, &a2a.SendMessageRequest{Message: msg})
	if err != nil {
		return InvokeResponse{}, fmt.Errorf("send %s a2a message: %w", a.spec.id, err)
	}

	text, taskID := extractSendMessageText(result)
	return InvokeResponse{
		AgentID:      a.spec.id,
		Mode:         ModeRemoteA2A,
		Text:         text,
		RemoteTaskID: taskID,
	}, nil
}

func extractSendMessageText(result a2a.SendMessageResult) (string, string) {
	switch value := result.(type) {
	case *a2a.Message:
		if value == nil {
			return "", ""
		}
		return joinTextParts(value.Parts), string(value.TaskID)
	case *a2a.Task:
		if value == nil {
			return "", ""
		}
		return extractTaskText(value), string(value.ID)
	default:
		return "", ""
	}
}

func extractTaskText(task *a2a.Task) string {
	var chunks []string
	for _, artifact := range task.Artifacts {
		if artifact == nil {
			continue
		}
		if text := joinTextParts(artifact.Parts); text != "" {
			chunks = append(chunks, text)
		}
	}
	if len(chunks) > 0 {
		return strings.Join(chunks, "\n")
	}
	if task.Status.Message != nil {
		return joinTextParts(task.Status.Message.Parts)
	}
	return string(task.Status.State)
}

func joinTextParts(parts a2a.ContentParts) string {
	var chunks []string
	for _, part := range parts {
		if part == nil {
			continue
		}
		if text := strings.TrimSpace(part.Text()); text != "" {
			chunks = append(chunks, text)
		}
	}
	return strings.Join(chunks, "\n")
}
