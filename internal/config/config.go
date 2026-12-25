// Package config parses and validates runtime configuration for open-composer.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultListenAddr is the default TCP address for the HTTP server.
	DefaultListenAddr = "127.0.0.1:8080"
	// DefaultBaseURL is the default public URL advertised in A2A agent cards.
	DefaultBaseURL = "http://127.0.0.1:8080"
	// DefaultNodeName is the default Ergo actor node identifier.
	DefaultNodeName = "open-composer@localhost"
	// DefaultHTTPTimeout is the default outbound HTTP timeout.
	DefaultHTTPTimeout = 10 * time.Second
	// DefaultShutdownTimeout is the default graceful shutdown deadline.
	DefaultShutdownTimeout = 5 * time.Second
)

var (
	// ErrInvalidAddr indicates that the configured listen address is not a valid host:port.
	ErrInvalidAddr = errors.New("invalid listen address")
	// ErrInvalidURL indicates that a configured URL is missing a valid http or https scheme or host.
	ErrInvalidURL = errors.New("invalid http url")
	// ErrInvalidNodeName indicates that the Ergo node name is not in name@host format.
	ErrInvalidNodeName = errors.New("invalid ergo node name")
	// ErrInvalidTimeout indicates that a configured timeout duration is not positive.
	ErrInvalidTimeout = errors.New("timeout must be positive")
)

// Config holds validated runtime settings for open-composer.
type Config struct {
	ListenAddr         string
	BaseURL            string
	NodeName           string
	ProxmoxMCPEndpoint string
	AntigravityA2AURL  string
	MistralA2AURL      string
	PiA2AURL           string
	HTTPTimeout        time.Duration
	ShutdownTimeout    time.Duration
	DisableErgoLogger  bool
}

// Default returns a Config populated with safe local defaults.
func Default() Config {
	return Config{
		ListenAddr:      DefaultListenAddr,
		BaseURL:         DefaultBaseURL,
		NodeName:        DefaultNodeName,
		HTTPTimeout:     DefaultHTTPTimeout,
		ShutdownTimeout: DefaultShutdownTimeout,
	}
}

// Parse reads configuration from environment variables and CLI flags.
func Parse(args []string, getenv func(string) string) (Config, error) {
	cfg := Default()
	if getenv != nil {
		applyEnv(&cfg, getenv)
	}

	fs := flag.NewFlagSet("open-composer", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&cfg.ListenAddr, "addr", cfg.ListenAddr, "HTTP listen address (host:port)")
	fs.StringVar(&cfg.BaseURL, "base-url", cfg.BaseURL, "Public base URL for A2A AgentCards")
	fs.StringVar(&cfg.NodeName, "node-name", cfg.NodeName, "Ergo node name (name@host)")
	fs.StringVar(&cfg.ProxmoxMCPEndpoint, "proxmox-mcp-url", cfg.ProxmoxMCPEndpoint, "External Proxmox MCP Streamable HTTP endpoint")
	fs.StringVar(&cfg.AntigravityA2AURL, "antigravity-a2a-url", cfg.AntigravityA2AURL, "Remote Antigravity A2A JSON-RPC endpoint")
	fs.StringVar(&cfg.MistralA2AURL, "mistral-a2a-url", cfg.MistralA2AURL, "Remote Mistral A2A JSON-RPC endpoint")
	fs.StringVar(&cfg.PiA2AURL, "pi-a2a-url", cfg.PiA2AURL, "Remote Pi A2A JSON-RPC endpoint")
	fs.DurationVar(&cfg.HTTPTimeout, "http-timeout", cfg.HTTPTimeout, "Outbound HTTP client timeout")
	fs.DurationVar(&cfg.ShutdownTimeout, "shutdown-timeout", cfg.ShutdownTimeout, "Graceful shutdown timeout")

	if err := fs.Parse(args); err != nil {
		return Config{}, fmt.Errorf("parse flags: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks every configuration field before startup.
func (c *Config) Validate() error {
	if _, _, err := net.SplitHostPort(c.ListenAddr); err != nil {
		return fmt.Errorf("%w %q: %w", ErrInvalidAddr, c.ListenAddr, err)
	}

	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if err := validateHTTPURL(c.BaseURL); err != nil {
		return fmt.Errorf("base url: %w", err)
	}

	if err := validateNodeName(c.NodeName); err != nil {
		return err
	}

	optionalURLs := []struct {
		name  string
		value *string
	}{
		{name: "proxmox mcp url", value: &c.ProxmoxMCPEndpoint},
		{name: "antigravity a2a url", value: &c.AntigravityA2AURL},
		{name: "mistral a2a url", value: &c.MistralA2AURL},
		{name: "pi a2a url", value: &c.PiA2AURL},
	}
	for _, item := range optionalURLs {
		trimmed := strings.TrimSpace(*item.value)
		*item.value = trimmed
		if trimmed == "" {
			continue
		}
		if err := validateHTTPURL(trimmed); err != nil {
			return fmt.Errorf("%s: %w", item.name, err)
		}
	}

	if c.HTTPTimeout <= 0 || c.ShutdownTimeout <= 0 {
		return ErrInvalidTimeout
	}
	return nil
}

func applyEnv(cfg *Config, getenv func(string) string) {
	if v := strings.TrimSpace(getenv("OPEN_COMPOSER_ADDR")); v != "" {
		cfg.ListenAddr = v
	}
	if v := strings.TrimSpace(getenv("OPEN_COMPOSER_BASE_URL")); v != "" {
		cfg.BaseURL = v
	}
	if v := strings.TrimSpace(getenv("OPEN_COMPOSER_NODE_NAME")); v != "" {
		cfg.NodeName = v
	}
	if v := strings.TrimSpace(getenv("OPEN_COMPOSER_PROXMOX_MCP_URL")); v != "" {
		cfg.ProxmoxMCPEndpoint = v
	}
	if v := strings.TrimSpace(getenv("OPEN_COMPOSER_ANTIGRAVITY_A2A_URL")); v != "" {
		cfg.AntigravityA2AURL = v
	}
	if v := strings.TrimSpace(getenv("OPEN_COMPOSER_MISTRAL_A2A_URL")); v != "" {
		cfg.MistralA2AURL = v
	}
	if v := strings.TrimSpace(getenv("OPEN_COMPOSER_PI_A2A_URL")); v != "" {
		cfg.PiA2AURL = v
	}
}

func validateHTTPURL(raw string) error {
	if raw == "" {
		return ErrInvalidURL
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%w %q: %w", ErrInvalidURL, raw, err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("%w %q", ErrInvalidURL, raw)
	}
	return nil
}

func validateNodeName(raw string) error {
	name, host, ok := strings.Cut(strings.TrimSpace(raw), "@")
	if !ok || name == "" || host == "" || strings.Contains(host, "@") {
		return fmt.Errorf("%w %q", ErrInvalidNodeName, raw)
	}
	return nil
}
