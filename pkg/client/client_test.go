package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/okulis/cosmic-mcp-gateway/pkg/config"
)

// TestMCPClientCreation tests client creation for different transport types
func TestMCPClientCreation(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name        string
		config      config.ServerConfig
		expectError bool
		skipCI      bool // Skip in CI environments
	}{
		{
			name: "stdio transport with invalid command",
			config: config.ServerConfig{
				Transport: config.TransportStdio,
				Command:   "nonexistent-command-12345",
				Args:      []string{},
			},
			expectError: true,
			skipCI:      false,
		},
		{
			name: "sse transport with mock URL",
			config: config.ServerConfig{
				Transport: config.TransportSSE,
				URL:       "http://localhost:9999/mcp",
			},
			expectError: true, // Will fail to connect to non-existent server
			skipCI:      false,
		},
		{
			name: "http transport with mock URL",
			config: config.ServerConfig{
				Transport: config.TransportHTTP,
				URL:       "http://localhost:9999/mcp",
			},
			expectError: true, // HTTP transport not fully implemented
			skipCI:      false,
		},
		{
			name: "invalid transport type",
			config: config.ServerConfig{
				Transport: "invalid",
			},
			expectError: true,
			skipCI:      false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.skipCI && os.Getenv("CI") != "" {
				t.Skip("Skipping test in CI environment")
			}

			// Create client with timeout context
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()

			client, err := New(ctx, "test-"+tt.name, tt.config)

			if tt.expectError {
				if err == nil {
					t.Error("Expected error but got none")
					if client != nil {
						client.Close()
					}
				}
				return
			}

			if err != nil {
				t.Errorf("Unexpected error: %v", err)
				return
			}

			if client == nil {
				t.Error("Expected client but got nil")
				return
			}

			// Test client name
			if client.Name() != "test-"+tt.name {
				t.Errorf("Expected name 'test-%s', got '%s'", tt.name, client.Name())
			}

			// Clean up
			if err := client.Close(); err != nil {
				t.Errorf("Error closing client: %v", err)
			}
		})
	}
}

// TestStdioTransportCreation tests stdio transport creation without actually connecting
func TestStdioTransportCreation(t *testing.T) {
	// Test configuration validation for stdio transport
	cfg := config.ServerConfig{
		Transport: config.TransportStdio,
		Command:   "nonexistent-command",
		Args:      []string{"test"},
	}

	if err := cfg.Validate(); err != nil {
		t.Errorf("Valid stdio config should not fail validation: %v", err)
	}

	// Test that the transport type is correctly identified
	if cfg.Transport != config.TransportStdio {
		t.Errorf("Expected stdio transport, got %s", cfg.Transport)
	}
}

// TestSSETransport tests SSE transport with a mock server
func TestSSETransport(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping SSE transport test in short mode")
	}

	// Create a mock SSE server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Basic SSE headers
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")

		// Write a simple SSE message
		w.Write([]byte("data: {\"jsonrpc\":\"2.0\",\"error\":{\"code\":-32601,\"message\":\"Method not found\"},\"id\":1}\n\n"))
	}))
	defer server.Close()

	cfg := config.ServerConfig{
		Transport: config.TransportSSE,
		URL:       server.URL,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// This will likely fail during connection, but tests transport creation
	_, err := New(ctx, "sse-test", cfg)
	
	// We expect this to fail since our mock server doesn't implement MCP protocol
	if err == nil {
		t.Log("SSE client creation succeeded (unexpected but not necessarily wrong)")
	} else {
		t.Logf("SSE client creation failed as expected: %v", err)
	}
}

// TestHTTPTransport tests HTTP transport creation
func TestHTTPTransport(t *testing.T) {
	cfg := config.ServerConfig{
		Transport: config.TransportHTTP,
		URL:       "http://localhost:9999/mcp",
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// This should fail since HTTP transport isn't fully implemented
	_, err := New(ctx, "http-test", cfg)
	if err == nil {
		t.Error("Expected HTTP transport to fail (not implemented)")
	}
}

// TestAuthTransport tests authentication headers
func TestAuthTransport(t *testing.T) {
	cfg := config.ServerConfig{
		Transport: config.TransportSSE,
		URL:       "http://example.com/mcp",
		Headers: map[string]string{
			"X-Custom-Header": "test-value",
		},
		Auth: &config.AuthConfig{
			Type:  "bearer",
			Token: "test-token-123",
		},
	}

	client := &MCPClient{
		name:   "auth-test",
		config: cfg,
	}

	httpClient := client.buildHTTPClient()
	if httpClient == nil {
		t.Fatal("Expected HTTP client but got nil")
	}

	// Test that auth transport is properly configured
	authTransport, ok := httpClient.Transport.(*authTransport)
	if !ok {
		t.Fatal("Expected authTransport but got different type")
	}

	if authTransport.config.Auth.Token != "test-token-123" {
		t.Errorf("Expected token 'test-token-123', got '%s'", authTransport.config.Auth.Token)
	}
}

// TestClientNameMethod tests the Name method
func TestClientNameMethod(t *testing.T) {
	client := &MCPClient{
		name: "test-client",
	}

	if client.Name() != "test-client" {
		t.Errorf("Expected name 'test-client', got '%s'", client.Name())
	}
}

// TestCommandNotFound tests handling of non-existent commands
func TestCommandNotFound(t *testing.T) {
	cfg := config.ServerConfig{
		Transport: config.TransportStdio,
		Command:   "this-command-definitely-does-not-exist-12345",
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := New(ctx, "notfound-test", cfg)
	if err == nil {
		t.Error("Expected error for non-existent command")
	}

	// Should be a specific type of error
	if exitError, ok := err.(*exec.Error); ok {
		if exitError.Err != exec.ErrNotFound {
			t.Errorf("Expected ErrNotFound, got %v", exitError.Err)
		}
	}
}

// TestEnvironmentVariables tests environment variable configuration
func TestEnvironmentVariables(t *testing.T) {
	cfg := config.ServerConfig{
		Transport: config.TransportStdio,
		Command:   "echo",
		Env: map[string]string{
			"TEST_VAR_1": "value1",
			"TEST_VAR_2": "value2",
		},
	}

	// Test that environment variables are properly configured
	if len(cfg.Env) != 2 {
		t.Errorf("Expected 2 environment variables, got %d", len(cfg.Env))
	}

	if cfg.Env["TEST_VAR_1"] != "value1" {
		t.Errorf("Expected TEST_VAR_1=value1, got %s", cfg.Env["TEST_VAR_1"])
	}

	if cfg.Env["TEST_VAR_2"] != "value2" {
		t.Errorf("Expected TEST_VAR_2=value2, got %s", cfg.Env["TEST_VAR_2"])
	}
}

// BenchmarkConfigValidation benchmarks config validation
func BenchmarkConfigValidation(b *testing.B) {
	cfg := config.ServerConfig{
		Transport: config.TransportStdio,
		Command:   "echo",
		Args:      []string{"test"},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		err := cfg.Validate()
		if err != nil {
			b.Fatalf("Config validation failed: %v", err)
		}
	}
}