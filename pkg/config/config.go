package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Default timeout values (in seconds)
const (
	DefaultRequestTimeout        = 300 // 5 minutes
	DefaultIdleConnTimeout       = 90  // 90 seconds
	DefaultMaxIdleConns          = 100
	DefaultMaxIdleConnsPerHost   = 10
	DefaultMaxConnsPerHost       = 0  // unlimited
	DefaultKeepAlive             = 30 // 30 seconds
	DefaultDialTimeout           = 30 // 30 seconds
	DefaultTLSHandshakeTimeout   = 10 // 10 seconds
	DefaultResponseHeaderTimeout = 30 // 30 seconds
	DefaultExpectContinueTimeout = 1  // 1 second
	DefaultMaxRetries            = 2  // 2 retries (3 total attempts)
)

type MCPConfig struct {
	Servers map[string]GatewayConfig `json:"mcpServers"`
}

// GatewayConfig represents the configuration for the gateway itself
type GatewayConfig struct {
	// Gateway executable configuration
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`

	// Backend servers that the gateway will proxy to
	Servers map[string]ServerConfig `json:"servers,omitempty"`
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
	Type      string        `json:"type,omitempty"`      // For backwards compatibility

	// For stdio transport
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`

	// For SSE/HTTP transport
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`

	// Authentication
	Auth *AuthConfig `json:"auth,omitempty"`

	// Timeout configuration (in seconds)
	// Using pointers to distinguish between unset (nil) and explicitly set to 0
	RequestTimeout        *int `json:"request_timeout,omitempty"`         // Default: 300 seconds
	IdleConnTimeout       *int `json:"idle_conn_timeout,omitempty"`       // Default: 90 seconds
	MaxIdleConns          *int `json:"max_idle_conns,omitempty"`          // Default: 100
	MaxIdleConnsPerHost   *int `json:"max_idle_conns_per_host,omitempty"` // Default: 10
	MaxConnsPerHost       *int `json:"max_conns_per_host,omitempty"`      // Default: 0 (unlimited)
	KeepAlive             *int `json:"keep_alive,omitempty"`              // Default: 30 seconds
	DialTimeout           *int `json:"dial_timeout,omitempty"`            // Default: 30 seconds
	TLSHandshakeTimeout   *int `json:"tls_handshake_timeout,omitempty"`   // Default: 10 seconds
	ResponseHeaderTimeout *int `json:"response_header_timeout,omitempty"` // Default: 30 seconds
	ExpectContinueTimeout *int `json:"expect_continue_timeout,omitempty"` // Default: 1 second
	MaxRetries            *int `json:"max_retries,omitempty"`             // Default: 2 retries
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
	// Handle backwards compatibility with "type" field
	if sc.Transport == "" && sc.Type != "" {
		switch sc.Type {
		case "sse":
			sc.Transport = TransportSSE
		case "http":
			sc.Transport = TransportHTTP
		case "stdio":
			sc.Transport = TransportStdio
		}
	}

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

	// Set default timeout values if not specified
	sc.SetDefaults()

	return nil
}

// SetDefaults sets default values for timeout configurations
func (sc *ServerConfig) SetDefaults() {
	if sc.RequestTimeout == nil {
		val := DefaultRequestTimeout
		sc.RequestTimeout = &val
	}
	if sc.IdleConnTimeout == nil {
		val := DefaultIdleConnTimeout
		sc.IdleConnTimeout = &val
	}
	if sc.MaxIdleConns == nil {
		val := DefaultMaxIdleConns
		sc.MaxIdleConns = &val
	}
	if sc.MaxIdleConnsPerHost == nil {
		val := DefaultMaxIdleConnsPerHost
		sc.MaxIdleConnsPerHost = &val
	}
	if sc.KeepAlive == nil {
		val := DefaultKeepAlive
		sc.KeepAlive = &val
	}
	if sc.DialTimeout == nil {
		val := DefaultDialTimeout
		sc.DialTimeout = &val
	}
	if sc.TLSHandshakeTimeout == nil {
		val := DefaultTLSHandshakeTimeout
		sc.TLSHandshakeTimeout = &val
	}
	if sc.ResponseHeaderTimeout == nil {
		val := DefaultResponseHeaderTimeout
		sc.ResponseHeaderTimeout = &val
	}
	if sc.ExpectContinueTimeout == nil {
		val := DefaultExpectContinueTimeout
		sc.ExpectContinueTimeout = &val
	}
	if sc.MaxRetries == nil {
		val := DefaultMaxRetries
		sc.MaxRetries = &val
	}
	// MaxConnsPerHost can be nil or 0 (both mean unlimited)
	if sc.MaxConnsPerHost == nil {
		val := DefaultMaxConnsPerHost
		sc.MaxConnsPerHost = &val
	}
}

func (gc *GatewayConfig) Validate() error {
	// Validate all server configurations
	for name, serverConfig := range gc.Servers {
		if err := serverConfig.Validate(); err != nil {
			return fmt.Errorf("invalid config for server %s: %w", name, err)
		}
	}
	return nil
}

// ConfigFormat represents the detected configuration file format
type ConfigFormat string

const (
	FormatJSON ConfigFormat = "json"
	FormatTOML ConfigFormat = "toml"
	FormatUnknown ConfigFormat = "unknown"
)

// detectFormat detects the configuration file format based on file extension
// and content sniffing as fallback
func detectFormat(configPath string) ConfigFormat {
	ext := strings.ToLower(filepath.Ext(configPath))
	switch ext {
	case ".json":
		return FormatJSON
	case ".toml":
		return FormatTOML
	default:
		// Try content sniffing
		data, err := os.ReadFile(configPath)
		if err == nil {
			// Try to parse as JSON first
			var testJSON interface{}
			if err := json.Unmarshal(data, &testJSON); err == nil {
				return FormatJSON
			}
			// Try to parse as TOML
			var testTOML interface{}
			if err := toml.Unmarshal(data, &testTOML); err == nil {
				return FormatTOML
			}
		}
		return FormatUnknown
	}
}

// TOML-specific structures for parsing
type tomlMCPConfig struct {
	MCPServers map[string]tomlGatewayConfig `toml:"mcp_servers"`
}

type tomlGatewayConfig struct {
	Command string                      `toml:"command,omitempty"`
	Args    []string                    `toml:"args,omitempty"`
	Env     map[string]string           `toml:"env,omitempty"`
	Servers map[string]tomlServerConfig `toml:"servers,omitempty"`
}

type tomlServerConfig struct {
	Transport string                      `toml:"transport,omitempty"`
	Type      string                      `toml:"type,omitempty"`
	Command   string                      `toml:"command,omitempty"`
	Args      []string                    `toml:"args,omitempty"`
	Env       map[string]string           `toml:"env,omitempty"`
	URL       string                      `toml:"url,omitempty"`
	Headers   map[string]string           `toml:"headers,omitempty"`
	Auth      *tomlAuthConfig             `toml:"auth,omitempty"`
}

type tomlAuthConfig struct {
	Type   string `toml:"type,omitempty"`
	Token  string `toml:"token,omitempty"`
	User   string `toml:"user,omitempty"`
	Pass   string `toml:"pass,omitempty"`
	Client string `toml:"client,omitempty"`
	Secret string `toml:"secret,omitempty"`
}

// convertTOMLToMCPConfig converts TOML structure to MCPConfig
func convertTOMLToMCPConfig(tomlConfig *tomlMCPConfig) *MCPConfig {
	config := &MCPConfig{
		Servers: make(map[string]GatewayConfig),
	}

	for name, tomlGateway := range tomlConfig.MCPServers {
		gatewayConfig := GatewayConfig{
			Command: tomlGateway.Command,
			Args:    tomlGateway.Args,
			Env:     tomlGateway.Env,
			Servers: make(map[string]ServerConfig),
		}

		for serverName, tomlServer := range tomlGateway.Servers {
			serverConfig := ServerConfig{
				Transport: TransportType(tomlServer.Transport),
				Type:      tomlServer.Type,
				Command:   tomlServer.Command,
				Args:      tomlServer.Args,
				Env:       tomlServer.Env,
				URL:       tomlServer.URL,
				Headers:   tomlServer.Headers,
			}

			if tomlServer.Auth != nil {
				serverConfig.Auth = &AuthConfig{
					Type:   tomlServer.Auth.Type,
					Token:  tomlServer.Auth.Token,
					User:   tomlServer.Auth.User,
					Pass:   tomlServer.Auth.Pass,
					Client: tomlServer.Auth.Client,
					Secret: tomlServer.Auth.Secret,
				}
			}

			gatewayConfig.Servers[serverName] = serverConfig
		}

		config.Servers[name] = gatewayConfig
	}

	return config
}

// loadJSON loads configuration from JSON format
func loadJSON(filepath string) (*MCPConfig, error) {
	data, err := os.ReadFile(filepath)
	if err != nil {
		return nil, err
	}

	var config MCPConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse JSON: %w", err)
	}

	return &config, nil
}

// loadTOML loads configuration from TOML format
func loadTOML(filepath string) (*MCPConfig, error) {
	data, err := os.ReadFile(filepath)
	if err != nil {
		return nil, err
	}

	var tomlConfig tomlMCPConfig
	if err := toml.Unmarshal(data, &tomlConfig); err != nil {
		return nil, fmt.Errorf("failed to parse TOML: %w", err)
	}

	config := convertTOMLToMCPConfig(&tomlConfig)
	return config, nil
}

// Load loads configuration from either JSON or TOML format
// It automatically detects the format based on file extension and content
func Load(configPath string) (*MCPConfig, error) {
	format := detectFormat(configPath)
	if format == FormatUnknown {
		// Default to JSON for backward compatibility
		format = FormatJSON
	}

	var config *MCPConfig
	var err error

	switch format {
	case FormatJSON:
		config, err = loadJSON(configPath)
	case FormatTOML:
		config, err = loadTOML(configPath)
	default:
		return nil, fmt.Errorf("unsupported configuration format")
	}

	if err != nil {
		return nil, err
	}

	// Validate all gateway configurations
	for name, gatewayConfig := range config.Servers {
		if err := gatewayConfig.Validate(); err != nil {
			return nil, fmt.Errorf("invalid config for gateway %s: %w", name, err)
		}
	}

	return config, nil
}

// GetGatewayServers extracts the servers from the gateway configuration
// This function looks for the gateway entry and returns its servers
func GetGatewayServers(config *MCPConfig, gatewayName string) (map[string]ServerConfig, error) {
	gatewayConfig, exists := config.Servers[gatewayName]
	if !exists {
		return nil, fmt.Errorf("gateway %s not found in configuration", gatewayName)
	}

	if len(gatewayConfig.Servers) == 0 {
		return nil, fmt.Errorf("no servers configured for gateway %s", gatewayName)
	}

	return gatewayConfig.Servers, nil
}
