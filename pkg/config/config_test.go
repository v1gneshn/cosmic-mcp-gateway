package config

import (
	"os"
	"testing"
)

func TestLoadValidConfig(t *testing.T) {
	// Create a temporary config file
	content := `{
		"mcpServers": {
			"test-stdio": {
				"transport": "stdio",
				"command": "echo",
				"args": ["hello"]
			},
			"test-sse": {
				"transport": "sse",
				"url": "https://example.com/mcp",
				"headers": {
					"Content-Type": "application/json"
				}
			},
			"test-http": {
				"transport": "http",
				"url": "https://example.com/mcp",
				"auth": {
					"type": "bearer",
					"token": "test-token"
				}
			}
		}
	}`

	tempFile, err := os.CreateTemp("", "mcp-config-*.json")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tempFile.Name())

	if _, err := tempFile.WriteString(content); err != nil {
		t.Fatalf("Failed to write to temp file: %v", err)
	}
	tempFile.Close()

	config, err := Load(tempFile.Name())
	if err != nil {
		t.Fatalf("Failed to load config: %v", err)
	}

	if len(config.Servers) != 3 {
		t.Errorf("Expected 3 servers, got %d", len(config.Servers))
	}

	// Test that servers were loaded (they're now top-level server configs)
	if len(config.Servers) != 3 {
		t.Errorf("Expected 3 servers, got %d", len(config.Servers))
	}
	
	// For the old format test, we expect GatewayConfig objects that don't have nested servers
	// So we just verify the basic structure loaded correctly
	for serverName, serverConfig := range config.Servers {
		if serverConfig.Servers != nil && len(serverConfig.Servers) > 0 {
			t.Errorf("Server %s unexpectedly has nested servers", serverName)
		}
	}
}

func TestLoadInvalidConfig(t *testing.T) {
	// Test with non-existent file
	_, err := Load("non-existent-file.json")
	if err == nil {
		t.Error("Expected error for non-existent file")
	}

	// Test with invalid JSON
	content := `{invalid json`
	tempFile, err := os.CreateTemp("", "mcp-invalid-*.json")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tempFile.Name())

	if _, err := tempFile.WriteString(content); err != nil {
		t.Fatalf("Failed to write to temp file: %v", err)
	}
	tempFile.Close()

	_, err = Load(tempFile.Name())
	if err == nil {
		t.Error("Expected error for invalid JSON")
	}
}

func TestServerConfigValidation(t *testing.T) {
	tests := []struct {
		name        string
		config      ServerConfig
		expectError bool
	}{
		{
			name: "valid stdio config",
			config: ServerConfig{
				Transport: TransportStdio,
				Command:   "echo",
				Args:      []string{"hello"},
			},
			expectError: false,
		},
		{
			name: "stdio without command",
			config: ServerConfig{
				Transport: TransportStdio,
			},
			expectError: true,
		},
		{
			name: "valid sse config",
			config: ServerConfig{
				Transport: TransportSSE,
				URL:       "https://example.com/mcp",
			},
			expectError: false,
		},
		{
			name: "sse without url",
			config: ServerConfig{
				Transport: TransportSSE,
			},
			expectError: true,
		},
		{
			name: "valid http config",
			config: ServerConfig{
				Transport: TransportHTTP,
				URL:       "https://example.com/mcp",
			},
			expectError: false,
		},
		{
			name: "invalid transport",
			config: ServerConfig{
				Transport: "invalid",
			},
			expectError: true,
		},
		{
			name: "default transport",
			config: ServerConfig{
				Command: "echo",
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if tt.expectError && err == nil {
				t.Error("Expected validation error")
			}
			if !tt.expectError && err != nil {
				t.Errorf("Unexpected validation error: %v", err)
			}
		})
	}
}

func TestTransportTypes(t *testing.T) {
	tests := []struct {
		transport TransportType
		expected  string
	}{
		{TransportStdio, "stdio"},
		{TransportSSE, "sse"},
		{TransportHTTP, "http"},
	}

	for _, tt := range tests {
		if string(tt.transport) != tt.expected {
			t.Errorf("Expected %s, got %s", tt.expected, string(tt.transport))
		}
	}
}

func TestLoadGatewayConfig(t *testing.T) {
	// Test the new gateway configuration format
	content := `{
		"mcpServers": {
			"cosmic-mcp-gateway": {
				"command": "./build/mcp-gateway",
				"args": ["--mcp-json-path", "./sample-mcp.json"],
				"env": {
					"LUMEUS_CALLBACK_PORT": "38452"
				},
				"servers": {
					"git": {
						"transport": "stdio",
						"command": "docker",
						"args": ["run", "-i", "--rm", "ghcr.io/github/github-mcp-server"],
						"env": {
							"GITHUB_PERSONAL_ACCESS_TOKEN": "github_pat_example"
						}
					},
					"JIRA": {
						"url": "http://20.127.186.139:8081/mcp",
						"type": "sse",
						"transport": "sse"
					}
				}
			}
		}
	}`

	tempFile, err := os.CreateTemp("", "mcp-gateway-config-*.json")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tempFile.Name())

	if _, err := tempFile.WriteString(content); err != nil {
		t.Fatalf("Failed to write to temp file: %v", err)
	}
	tempFile.Close()

	config, err := Load(tempFile.Name())
	if err != nil {
		t.Fatalf("Failed to load config: %v", err)
	}

	if len(config.Servers) != 1 {
		t.Errorf("Expected 1 top-level server, got %d", len(config.Servers))
	}

	// Test gateway server
	gateway, ok := config.Servers["cosmic-mcp-gateway"]
	if !ok {
		t.Error("cosmic-mcp-gateway server not found")
	}
	if gateway.Command != "./build/mcp-gateway" {
		t.Errorf("Expected command './build/mcp-gateway', got %s", gateway.Command)
	}

	// Test GetGatewayServers function
	gatewayServers, err := GetGatewayServers(config, "cosmic-mcp-gateway")
	if err != nil {
		t.Fatalf("Failed to get gateway servers: %v", err)
	}
	if len(gatewayServers) != 2 {
		t.Errorf("Expected 2 gateway servers, got %d", len(gatewayServers))
	}

	// Test git server
	git, ok := gatewayServers["git"]
	if !ok {
		t.Error("git server not found in gateway servers")
	}
	if git.Transport != TransportStdio {
		t.Errorf("Expected stdio transport for git, got %s", git.Transport)
	}
	if git.Command != "docker" {
		t.Errorf("Expected command 'docker' for git, got %s", git.Command)
	}

	// Test JIRA server
	jira, ok := gatewayServers["JIRA"]
	if !ok {
		t.Error("JIRA server not found in gateway servers")
	}
	if jira.Transport != TransportSSE {
		t.Errorf("Expected sse transport for JIRA, got %s", jira.Transport)
	}
	if jira.URL != "http://20.127.186.139:8081/mcp" {
		t.Errorf("Expected URL 'http://20.127.186.139:8081/mcp' for JIRA, got %s", jira.URL)
	}
}

func TestGetGatewayServersNonExistent(t *testing.T) {
	// Test GetGatewayServers with non-existent gateway
	content := `{
		"mcpServers": {
			"regular-server": {
				"transport": "stdio",
				"command": "echo"
			}
		}
	}`

	tempFile, err := os.CreateTemp("", "mcp-config-*.json")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tempFile.Name())

	if _, err := tempFile.WriteString(content); err != nil {
		t.Fatalf("Failed to write to temp file: %v", err)
	}
	tempFile.Close()

	config, err := Load(tempFile.Name())
	if err != nil {
		t.Fatalf("Failed to load config: %v", err)
	}

	// Should return error for non-existent gateway
	gatewayServers, err := GetGatewayServers(config, "non-existent-gateway")
	if err == nil {
		t.Error("Expected error for non-existent gateway")
	}
	if gatewayServers != nil {
		t.Errorf("Expected nil gateway servers for non-existent gateway, got %d", len(gatewayServers))
	}
}