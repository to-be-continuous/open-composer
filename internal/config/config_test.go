package config_test

import (
	"errors"
	"testing"
	"time"

	"github.com/to-be-continuous/open-composer/internal/config"
)

func TestParseDefaultsAndEnvAndFlags(t *testing.T) {
	t.Parallel()

	env := map[string]string{
		"OPEN_COMPOSER_ADDR":                "127.0.0.1:9090",
		"OPEN_COMPOSER_BASE_URL":            "https://composer.example.com/",
		"OPEN_COMPOSER_NODE_NAME":           "composer@cluster.local",
		"OPEN_COMPOSER_PROXMOX_MCP_URL":     "http://127.0.0.1:8090/mcp",
		"OPEN_COMPOSER_ANTIGRAVITY_A2A_URL": "http://127.0.0.1:9001/a2a",
		"OPEN_COMPOSER_MISTRAL_A2A_URL":     "http://127.0.0.1:9002/a2a",
		"OPEN_COMPOSER_PI_A2A_URL":          "http://127.0.0.1:9003/a2a",
	}
	getenv := func(key string) string { return env[key] }

	cfg, err := config.Parse([]string{"-addr", "127.0.0.1:7070", "-http-timeout", "15s"}, getenv)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}

	if cfg.ListenAddr != "127.0.0.1:7070" {
		t.Fatalf("ListenAddr = %q, want 127.0.0.1:7070", cfg.ListenAddr)
	}
	if cfg.BaseURL != "https://composer.example.com" {
		t.Fatalf("BaseURL = %q, want trimmed URL", cfg.BaseURL)
	}
	if cfg.NodeName != "composer@cluster.local" {
		t.Fatalf("NodeName = %q, want composer@cluster.local", cfg.NodeName)
	}
	if cfg.ProxmoxMCPEndpoint != "http://127.0.0.1:8090/mcp" {
		t.Fatalf("ProxmoxMCPEndpoint = %q", cfg.ProxmoxMCPEndpoint)
	}
	if cfg.AntigravityA2AURL != "http://127.0.0.1:9001/a2a" ||
		cfg.MistralA2AURL != "http://127.0.0.1:9002/a2a" ||
		cfg.PiA2AURL != "http://127.0.0.1:9003/a2a" {
		t.Fatalf("unexpected A2A URLs: %+v", cfg)
	}
	if cfg.HTTPTimeout != 15*time.Second {
		t.Fatalf("HTTPTimeout = %v, want 15s", cfg.HTTPTimeout)
	}
}

func TestParseValidationErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		args []string
		want error
	}{
		{
			name: "invalid listen addr",
			args: []string{"-addr", "not-a-host-port"},
			want: config.ErrInvalidAddr,
		},
		{
			name: "invalid base url scheme",
			args: []string{"-base-url", "ftp://example.com"},
			want: config.ErrInvalidURL,
		},
		{
			name: "empty base url",
			args: []string{"-base-url", ""},
			want: config.ErrInvalidURL,
		},
		{
			name: "invalid node name",
			args: []string{"-node-name", "missing-host"},
			want: config.ErrInvalidNodeName,
		},
		{
			name: "invalid proxmox url",
			args: []string{"-proxmox-mcp-url", "://bad"},
			want: config.ErrInvalidURL,
		},
		{
			name: "non-positive timeout",
			args: []string{"-http-timeout", "0s"},
			want: config.ErrInvalidTimeout,
		},
		{
			name: "unknown flag",
			args: []string{"-unknown-flag"},
			want: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := config.Parse(tc.args, nil)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func FuzzParse(f *testing.F) {
	f.Add("127.0.0.1:8080", "http://127.0.0.1:8080", "open-composer@localhost")
	f.Add("invalid", "ftp://bad", "badnode")

	f.Fuzz(func(t *testing.T, addr, baseURL, nodeName string) {
		cfg, err := config.Parse([]string{
			"-addr", addr,
			"-base-url", baseURL,
			"-node-name", nodeName,
		}, nil)
		if err == nil {
			if cfg.ListenAddr == "" || cfg.BaseURL == "" || cfg.NodeName == "" {
				t.Fatalf("validated config must not have empty required fields: %+v", cfg)
			}
		}
	})
}
