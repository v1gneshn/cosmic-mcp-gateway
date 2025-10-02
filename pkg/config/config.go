package config

import (
	"encoding/json"
	"fmt"
	"os"
)

type MCPConfig struct {
	Servers map[string]ServerConfig `json:"mcpServers"`
}

type TransportType string

const (
	TransportStdio TransportType = "stdio"
	TransportSSE   TransportType = "sse"
	TransportHTTP  TransportType = "http"
)

type ServerConfig struct {
	// Transport configuration
	Transport TransportType `json:"transport,omitempty"` // stdio, sse, or http
	
	// For stdio transport
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	
	// For SSE/HTTP transport
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	
	// Authentication
	Auth *AuthConfig `json:"auth,omitempty"`
}

type AuthConfig struct {
	Type   string `json:"type,omitempty"`   // "bearer", "basic", "oauth"
	Token  string `json:"token,omitempty"`  // for bearer auth
	User   string `json:"user,omitempty"`   // for basic auth
	Pass   string `json:"pass,omitempty"`   // for basic auth
	Client string `json:"client,omitempty"` // for oauth
	Secret string `json:"secret,omitempty"` // for oauth
}

func (sc *ServerConfig) Validate() error {
	if sc.Transport == "" {
		sc.Transport = TransportStdio // default to stdio
	}

	switch sc.Transport {
	case TransportStdio:
		if sc.Command == "" {
			return fmt.Errorf("command is required for stdio transport")
		}
	case TransportSSE, TransportHTTP:
		if sc.URL == "" {
			return fmt.Errorf("url is required for %s transport", sc.Transport)
		}
	default:
		return fmt.Errorf("unsupported transport type: %s", sc.Transport)
	}

	return nil
}

func Load(filepath string) (*MCPConfig, error) {
	data, err := os.ReadFile(filepath)
	if err != nil {
		return nil, err
	}

	var config MCPConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}

	// Validate all server configurations
	for name, serverConfig := range config.Servers {
		if err := serverConfig.Validate(); err != nil {
			return nil, fmt.Errorf("invalid config for server %s: %w", name, err)
		}
	}

	return &config, nil
}