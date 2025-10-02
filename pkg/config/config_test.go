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

	// Test stdio transport
	stdio, ok := config.Servers["test-stdio"]
	if !ok {
		t.Error("stdio server not found")
	}
	if stdio.Transport != TransportStdio {
		t.Errorf("Expected stdio transport, got %s", stdio.Transport)
	}
	if stdio.Command != "echo" {
		t.Errorf("Expected command 'echo', got %s", stdio.Command)
	}

	// Test SSE transport
	sse, ok := config.Servers["test-sse"]
	if !ok {
		t.Error("sse server not found")
	}
	if sse.Transport != TransportSSE {
		t.Errorf("Expected sse transport, got %s", sse.Transport)
	}
	if sse.URL != "https://example.com/mcp" {
		t.Errorf("Expected URL 'https://example.com/mcp', got %s", sse.URL)
	}

	// Test HTTP transport
	http, ok := config.Servers["test-http"]
	if !ok {
		t.Error("http server not found")
	}
	if http.Transport != TransportHTTP {
		t.Errorf("Expected http transport, got %s", http.Transport)
	}
	if http.Auth == nil || http.Auth.Type != "bearer" {
		t.Error("Expected bearer auth")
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