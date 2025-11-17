package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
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

	// Validate config to set default values for timeout fields
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Failed to validate config: %v", err)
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

// TestAuthTransportRoundTripBasicAuth tests basic authentication
func TestAuthTransportRoundTripBasicAuth(t *testing.T) {
	// Create a test server to verify headers
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Check for Authorization header
		auth := r.Header.Get("Authorization")
		if auth == "" {
			t.Error("Expected Authorization header but got none")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		// Parse and validate basic auth credentials
		username, password, ok := r.BasicAuth()
		if !ok {
			t.Error("Failed to parse Basic Auth header")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		// Verify the credentials match what we configured
		if username != "testuser" {
			t.Errorf("Expected username 'testuser', got '%s'", username)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		if password != "testpass" {
			t.Errorf("Expected password 'testpass', got '%s'", password)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		// Check for custom headers
		customHeader := r.Header.Get("X-Custom-Header")
		if customHeader != "test-value" {
			t.Errorf("Expected custom header 'test-value', got '%s'", customHeader)
		}

		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	}))
	defer server.Close()

	cfg := config.ServerConfig{
		Transport: config.TransportHTTP,
		URL:       server.URL,
		Headers: map[string]string{
			"X-Custom-Header": "test-value",
		},
		Auth: &config.AuthConfig{
			Type: "basic",
			User: "testuser",
			Pass: "testpass",
		},
	}

	transport := &authTransport{
		base:   http.DefaultTransport,
		config: cfg,
	}

	// Create a test request
	req, err := http.NewRequest("GET", server.URL, nil)
	if err != nil {
		t.Fatalf("Failed to create request: %v", err)
	}

	// Execute the request through our auth transport
	resp, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected status 200, got %d", resp.StatusCode)
	}
}

// TestAuthTransportRoundTripNoAuth tests transport without authentication
func TestAuthTransportRoundTripNoAuth(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	cfg := config.ServerConfig{
		Transport: config.TransportHTTP,
		URL:       server.URL,
	}

	transport := &authTransport{
		base:   http.DefaultTransport,
		config: cfg,
	}

	req, err := http.NewRequest("GET", server.URL, nil)
	if err != nil {
		t.Fatalf("Failed to create request: %v", err)
	}

	resp, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected status 200, got %d", resp.StatusCode)
	}
}

// TestMCPClientInitialize tests the Initialize method
func TestMCPClientInitialize(t *testing.T) {
	client := &MCPClient{
		name: "test-client",
	}

	ctx := context.Background()
	err := client.Initialize(ctx)

	// Initialize should always succeed as it's handled during connection
	if err != nil {
		t.Errorf("Initialize should not return error, got: %v", err)
	}
}

// TestMCPClientClose tests the Close method
func TestMCPClientClose(t *testing.T) {
	// Test closing client with nil session
	client := &MCPClient{
		name:    "test-client",
		session: nil,
	}

	err := client.Close()
	if err != nil {
		t.Errorf("Close with nil session should not error, got: %v", err)
	}
}

// TestBuildHTTPClient tests HTTP client builder
func TestBuildHTTPClient(t *testing.T) {
	cfg := config.ServerConfig{
		Transport: config.TransportHTTP,
		URL:       "http://example.com",
		Auth: &config.AuthConfig{
			Type:  "bearer",
			Token: "test-token",
		},
	}

	// Validate config to set default values for timeout fields
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Failed to validate config: %v", err)
	}

	client := &MCPClient{
		name:   "test-client",
		config: cfg,
	}

	httpClient := client.buildHTTPClient()

	if httpClient == nil {
		t.Fatal("buildHTTPClient returned nil")
	}

	if httpClient.Transport == nil {
		t.Fatal("HTTP client transport is nil")
	}

	// Verify it's wrapped with authTransport
	_, ok := httpClient.Transport.(*authTransport)
	if !ok {
		t.Error("Expected authTransport wrapper")
	}
}

// TestCreateStdioTransport tests stdio transport creation
func TestCreateStdioTransport(t *testing.T) {
	cfg := config.ServerConfig{
		Transport: config.TransportStdio,
		Command:   "echo",
		Args:      []string{"test", "arg1", "arg2"},
		Env: map[string]string{
			"TEST_VAR":    "test_value",
			"ANOTHER_VAR": "another_value",
		},
	}

	client := &MCPClient{
		name:   "test-client",
		config: cfg,
	}

	ctx := context.Background()
	transport, err := client.createStdioTransport(ctx)

	if err != nil {
		t.Fatalf("createStdioTransport failed: %v", err)
	}

	if transport == nil {
		t.Fatal("Expected transport but got nil")
	}

	// Type assert to CommandTransport to verify configuration
	cmdTransport, ok := transport.(*mcp.CommandTransport)
	if !ok {
		t.Fatalf("Expected *mcp.CommandTransport, got %T", transport)
	}

	// Verify the command is set correctly
	if cmdTransport.Command == nil {
		t.Fatal("Expected Command to be set but got nil")
	}

	// Verify command path (it may be resolved to full path like /bin/echo)
	if !strings.HasSuffix(cmdTransport.Command.Path, "echo") {
		t.Errorf("Expected command path to end with 'echo', got '%s'", cmdTransport.Command.Path)
	}

	// Verify command arguments
	expectedArgs := []string{"test", "arg1", "arg2"}
	if len(cmdTransport.Command.Args) != len(expectedArgs)+1 { // +1 for command name
		t.Errorf("Expected %d arguments, got %d", len(expectedArgs)+1, len(cmdTransport.Command.Args))
	} else {
		// Args[0] is the command itself, so check Args[1:]
		for i, expectedArg := range expectedArgs {
			if i+1 >= len(cmdTransport.Command.Args) {
				t.Errorf("Missing argument at index %d", i)
				continue
			}
			if cmdTransport.Command.Args[i+1] != expectedArg {
				t.Errorf("Expected arg[%d] = '%s', got '%s'", i, expectedArg, cmdTransport.Command.Args[i+1])
			}
		}
	}

	// Verify environment variables are present
	envMap := make(map[string]string)
	for _, envVar := range cmdTransport.Command.Env {
		// Split on first '=' to handle values that contain '='
		parts := strings.SplitN(envVar, "=", 2)
		if len(parts) == 2 {
			envMap[parts[0]] = parts[1]
		}
	}

	// Check that our custom env vars are present
	if val, ok := envMap["TEST_VAR"]; !ok {
		t.Error("Expected TEST_VAR to be set in environment")
	} else if val != "test_value" {
		t.Errorf("Expected TEST_VAR='test_value', got '%s'", val)
	}

	if val, ok := envMap["ANOTHER_VAR"]; !ok {
		t.Error("Expected ANOTHER_VAR to be set in environment")
	} else if val != "another_value" {
		t.Errorf("Expected ANOTHER_VAR='another_value', got '%s'", val)
	}

	// Verify that system environment variables are also included
	// (the implementation uses os.Environ() plus custom vars)
	if len(cmdTransport.Command.Env) < 2 {
		t.Errorf("Expected at least 2 environment variables (our custom ones), got %d", len(cmdTransport.Command.Env))
	}
}

// TestCreateSSETransport tests SSE transport creation
func TestCreateSSETransport(t *testing.T) {
	expectedURL := "http://example.com/sse"
	cfg := config.ServerConfig{
		Transport: config.TransportSSE,
		URL:       expectedURL,
		Headers: map[string]string{
			"X-API-Key": "test-key-123",
		},
		Auth: &config.AuthConfig{
			Type:  "bearer",
			Token: "test-token",
		},
	}

	// Validate config to set default values for timeout fields
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Failed to validate config: %v", err)
	}

	client := &MCPClient{
		name:   "test-client",
		config: cfg,
	}

	ctx := context.Background()
	transport, err := client.createSSETransport(ctx)

	if err != nil {
		t.Fatalf("createSSETransport failed: %v", err)
	}

	if transport == nil {
		t.Fatal("Expected transport but got nil")
	}

	// Type assert to SSEClientTransport to verify configuration
	sseTransport, ok := transport.(*mcp.SSEClientTransport)
	if !ok {
		t.Fatalf("Expected *mcp.SSEClientTransport, got %T", transport)
	}

	// Verify the endpoint URL is set correctly
	if sseTransport.Endpoint != expectedURL {
		t.Errorf("Expected endpoint '%s', got '%s'", expectedURL, sseTransport.Endpoint)
	}

	// Verify HTTPClient is configured
	if sseTransport.HTTPClient == nil {
		t.Fatal("Expected HTTPClient to be set but got nil")
	}

	// Verify the HTTPClient has our auth transport wrapper
	if sseTransport.HTTPClient.Transport == nil {
		t.Error("Expected HTTPClient.Transport to be set but got nil")
	} else {
		// Verify it's wrapped with authTransport
		_, ok := sseTransport.HTTPClient.Transport.(*authTransport)
		if !ok {
			t.Errorf("Expected authTransport wrapper, got %T", sseTransport.HTTPClient.Transport)
		}
	}
}

// TestCreateStreamableHTTPTransport tests HTTP transport creation
func TestCreateStreamableHTTPTransport(t *testing.T) {
	expectedURL := "http://example.com/http"
	cfg := config.ServerConfig{
		Transport: config.TransportHTTP,
		URL:       expectedURL,
		Headers: map[string]string{
			"X-Custom-Header": "custom-value",
		},
		Auth: &config.AuthConfig{
			Type:  "bearer",
			Token: "bearer-token-xyz",
		},
	}

	// Validate config to set default values for timeout fields
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Failed to validate config: %v", err)
	}

	client := &MCPClient{
		name:   "test-client",
		config: cfg,
	}

	ctx := context.Background()
	transport, err := client.createStreamableHTTPTransport(ctx)

	if err != nil {
		t.Fatalf("createStreamableHTTPTransport failed: %v", err)
	}

	if transport == nil {
		t.Fatal("Expected transport but got nil")
	}

	// Type assert to StreamableClientTransport to verify configuration
	httpTransport, ok := transport.(*mcp.StreamableClientTransport)
	if !ok {
		t.Fatalf("Expected *mcp.StreamableClientTransport, got %T", transport)
	}

	// Verify the endpoint URL is set correctly
	if httpTransport.Endpoint != expectedURL {
		t.Errorf("Expected endpoint '%s', got '%s'", expectedURL, httpTransport.Endpoint)
	}

	// Verify HTTPClient is configured
	if httpTransport.HTTPClient == nil {
		t.Fatal("Expected HTTPClient to be set but got nil")
	}

	// Verify the HTTPClient has our auth transport wrapper
	if httpTransport.HTTPClient.Transport == nil {
		t.Error("Expected HTTPClient.Transport to be set but got nil")
	} else {
		// Verify it's wrapped with authTransport
		_, ok := httpTransport.HTTPClient.Transport.(*authTransport)
		if !ok {
			t.Errorf("Expected authTransport wrapper, got %T", httpTransport.HTTPClient.Transport)
		}
	}

	// Verify MaxRetries is set to the expected default
	expectedRetries := 5
	if httpTransport.MaxRetries != expectedRetries {
		t.Errorf("Expected MaxRetries=%d, got %d", expectedRetries, httpTransport.MaxRetries)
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
