package gateway

import (
	"context"
	"testing"

	"github.com/okulis/cosmic-mcp-gateway/pkg/config"
)

func TestMCPGatewayCreation(t *testing.T) {
	// Test gateway creation will fail if no real servers can connect
	// This is expected behavior, so we test that the error is appropriate
	servers := map[string]config.ServerConfig{
		"test-server": {
			Transport: config.TransportStdio,
			Command:   "echo",
			Args:      []string{"hello"},
		},
	}

	ctx := context.Background()
	gateway, err := NewMCPGateway(ctx, "test-gateway", servers)
	
	// Since echo doesn't implement MCP protocol, we expect connection to fail
	if err == nil {
		t.Error("Expected gateway creation to fail with echo command (not MCP server)")
		if gateway != nil {
			gateway.Close()
		}
		return
	}

	// Verify the error is about connection failure
	expectedErrMsg := "failed to connect to any backend servers"
	if err.Error() != expectedErrMsg {
		t.Errorf("Expected error %q, got %q", expectedErrMsg, err.Error())
	}
}

func TestMCPGatewayCreationWithInvalidServer(t *testing.T) {
	servers := map[string]config.ServerConfig{
		"invalid-server": {
			Transport: "invalid-transport",
		},
	}

	ctx := context.Background()
	gateway, err := NewMCPGateway(ctx, "test-gateway", servers)
	
	// Should fail because no servers can be connected (invalid transport)
	if err == nil {
		t.Error("Expected gateway creation to fail with invalid transport")
		if gateway != nil {
			gateway.Close()
		}
		return
	}

	// Verify the error is about connection failure
	expectedErrMsg := "failed to connect to any backend servers"
	if err.Error() != expectedErrMsg {
		t.Errorf("Expected error %q, got %q", expectedErrMsg, err.Error())
	}
}

func TestToolNamePrefixing(t *testing.T) {
	tests := []struct {
		serverName string
		toolName   string
		expected   string
	}{
		{"git", "create_issue", "git_create_issue"},
		{"JIRA", "extract_ticket_id", "JIRA_extract_ticket_id"},
		{"server-name", "tool-name", "server-name_tool-name"},
		{"", "tool", "_tool"},
	}

	for _, tt := range tests {
		result := prefixToolName(tt.serverName, tt.toolName)
		if result != tt.expected {
			t.Errorf("prefixToolName(%q, %q) = %q, want %q", 
				tt.serverName, tt.toolName, result, tt.expected)
		}
	}
}

func TestExtractServerFromToolName(t *testing.T) {
	tests := []struct {
		toolName       string
		expectedServer string
		expectedTool   string
		expectedError  bool
	}{
		{"git_create_issue", "git", "create_issue", false},
		{"JIRA_extract_ticket_id", "JIRA", "extract_ticket_id", false},
		{"server-name_tool-name", "server-name", "tool-name", false},
		{"no_underscore_tool", "no", "underscore_tool", false},
		{"", "", "", true},
		{"_tool", "", "tool", false},
		{"server_", "server", "", false},
		{"nounderscorehere", "", "", true},
	}

	for _, tt := range tests {
		server, tool, err := extractServerFromToolName(tt.toolName)
		
		if tt.expectedError {
			if err == nil {
				t.Errorf("extractServerFromToolName(%q) expected error but got none", tt.toolName)
			}
			continue
		}

		if err != nil {
			t.Errorf("extractServerFromToolName(%q) unexpected error: %v", tt.toolName, err)
			continue
		}

		if server != tt.expectedServer {
			t.Errorf("extractServerFromToolName(%q) server = %q, want %q", 
				tt.toolName, server, tt.expectedServer)
		}

		if tool != tt.expectedTool {
			t.Errorf("extractServerFromToolName(%q) tool = %q, want %q", 
				tt.toolName, tool, tt.expectedTool)
		}
	}
}

func TestGatewayWithEmptyServers(t *testing.T) {
	servers := make(map[string]config.ServerConfig)

	ctx := context.Background()
	gateway, err := NewMCPGateway(ctx, "test-gateway", servers)
	
	// Should fail because no servers are configured
	if err == nil {
		t.Error("Expected gateway creation to fail with empty servers")
		if gateway != nil {
			gateway.Close()
		}
		return
	}

	// Verify the error is about connection failure
	expectedErrMsg := "failed to connect to any backend servers"
	if err.Error() != expectedErrMsg {
		t.Errorf("Expected error %q, got %q", expectedErrMsg, err.Error())
	}
}

func TestGatewayName(t *testing.T) {
	// Since we can't easily create a successful gateway in tests,
	// we'll test that the correct error is returned and verify
	// the gateway construction logic separately via unit tests
	servers := map[string]config.ServerConfig{
		"test": {
			Transport: config.TransportStdio,
			Command:   "echo",
		},
	}

	ctx := context.Background()
	gateway, err := NewMCPGateway(ctx, "my-test-gateway", servers)
	
	// Should fail because echo doesn't implement MCP protocol
	if err == nil {
		t.Error("Expected gateway creation to fail with echo command")
		if gateway != nil {
			gateway.Close()
		}
		return
	}

	// Verify the error is about connection failure
	expectedErrMsg := "failed to connect to any backend servers"
	if err.Error() != expectedErrMsg {
		t.Errorf("Expected error %q, got %q", expectedErrMsg, err.Error())
	}
}


func TestToolRegistration(t *testing.T) {
	// This is more of an integration test that would require actual server connections
	// For now, we test the tool name manipulation functions which are core to the gateway
	
	serverName := "test-server"
	toolName := "test-tool"
	
	prefixed := prefixToolName(serverName, toolName)
	expectedPrefix := "test-server_test-tool"
	
	if prefixed != expectedPrefix {
		t.Errorf("Expected prefixed tool name %q, got %q", expectedPrefix, prefixed)
	}
	
	// Test extraction
	extractedServer, extractedTool, err := extractServerFromToolName(prefixed)
	if err != nil {
		t.Fatalf("Failed to extract server from tool name: %v", err)
	}
	
	if extractedServer != serverName {
		t.Errorf("Expected server %q, got %q", serverName, extractedServer)
	}
	
	if extractedTool != toolName {
		t.Errorf("Expected tool %q, got %q", toolName, extractedTool)
	}
}

func BenchmarkToolNamePrefixing(b *testing.B) {
	serverName := "test-server"
	toolName := "test-tool"
	
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = prefixToolName(serverName, toolName)
	}
}

func BenchmarkExtractServerFromToolName(b *testing.B) {
	toolName := "test-server_test-tool"
	
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _, _ = extractServerFromToolName(toolName)
	}
}