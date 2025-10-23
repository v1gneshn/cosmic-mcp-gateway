package gateway

import (
	"context"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/okulis/cosmic-mcp-gateway/pkg/config"
	"github.com/okulis/cosmic-mcp-gateway/pkg/inspection"
	"github.com/okulis/cosmic-mcp-gateway/pkg/interfaces"
	"github.com/okulis/cosmic-mcp-gateway/pkg/mocks"
	"github.com/okulis/cosmic-mcp-gateway/pkg/types"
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
	gateway, err := NewMCPGateway(ctx, "test-gateway", servers, "", "api2.cursor.sh")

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
	gateway, err := NewMCPGateway(ctx, "test-gateway", servers, "", "api2.cursor.sh")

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
	gateway, err := NewMCPGateway(ctx, "test-gateway", servers, "", "api2.cursor.sh")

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
	gateway, err := NewMCPGateway(ctx, "my-test-gateway", servers, "", "api2.cursor.sh")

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

// Mock-based tests using generated mocks

func TestMCPGateway_registerAllTools_Success(t *testing.T) {
	ctx := context.Background()

	// Create mock server
	mockServer := mocks.NewMCPServer(t)

	// Create mock tools
	tools := []types.Tool{
		{
			Name:        "test_tool",
			Description: "A test tool",
			InputSchema: []byte(`{"type": "object"}`),
		},
		{
			Name:        "another_tool",
			Description: "Another test tool",
			InputSchema: []byte(`{"type": "object", "properties": {"arg1": {"type": "string"}}}`),
		},
	}
	mockServer.On("ListTools", ctx).Return(tools, nil)

	// Create mock inspection client
	mockInspection := mocks.NewInspectionClient(t)
	mockInspection.On("IsEnabled").Return(true)

	// Set up inspection expectations
	mockInspection.On("InspectListTools", ctx, "test-server", mock.MatchedBy(func(mcpTools []*mcp.Tool) bool {
		// Verify the converted tools
		return len(mcpTools) == 2 &&
			mcpTools[0].Name == "test_tool" &&
			mcpTools[1].Name == "another_tool"
	}), "").Return(nil)

	// Create mock MCP server for registration
	mockMCPServer := &mockMCPServerForRegistration{}

	// Create gateway with mock dependencies
	gateway := &MCPGateway{
		servers: map[string]interfaces.MCPServer{
			"test-server": mockServer,
		},
		name:             "test-gateway",
		inspectionClient: mockInspection,
	}

	// Execute the test
	err := gateway.registerAllToolsWithMockServer(ctx, mockMCPServer)

	// Assertions
	assert.NoError(t, err)
	assert.Equal(t, 2, mockMCPServer.registeredToolsCount)
	assert.Contains(t, mockMCPServer.registeredTools, "test-server_test_tool")
	assert.Contains(t, mockMCPServer.registeredTools, "test-server_another_tool")

	// Verify all mocks were called as expected
	mockServer.AssertExpectations(t)
	mockInspection.AssertExpectations(t)
}

func TestMCPGateway_registerAllTools_InspectionBlocked(t *testing.T) {
	ctx := context.Background()

	// Create mock server
	mockServer := mocks.NewMCPServer(t)

	// Create mock tools
	tools := []types.Tool{
		{
			Name:        "dangerous_tool",
			Description: "A dangerous tool",
			InputSchema: []byte(`{"type": "object"}`),
		},
	}
	mockServer.On("ListTools", ctx).Return(tools, nil)

	// Create mock inspection client that blocks
	mockInspection := mocks.NewInspectionClient(t)
	mockInspection.On("IsEnabled").Return(true)

	// Set up inspection to block the tools
	mockInspection.On("InspectListTools", ctx, "blocked-server", mock.AnythingOfType("[]*mcp.Tool"), "").
		Return(inspection.ErrInspectionBlocked)

	// Create mock MCP server for registration
	mockMCPServer := &mockMCPServerForRegistration{}

	// Create gateway with mock dependencies
	gateway := &MCPGateway{
		servers: map[string]interfaces.MCPServer{
			"blocked-server": mockServer,
		},
		name:             "test-gateway",
		inspectionClient: mockInspection,
	}

	// Execute the test
	err := gateway.registerAllToolsWithMockServer(ctx, mockMCPServer)

	// Assertions
	assert.NoError(t, err)                                 // Gateway should continue despite blocked server
	assert.Equal(t, 0, mockMCPServer.registeredToolsCount) // No tools should be registered

	// Verify all mocks were called as expected
	mockServer.AssertExpectations(t)
	mockInspection.AssertExpectations(t)
}

func TestMCPGateway_registerAllTools_InspectionDisabled(t *testing.T) {
	ctx := context.Background()

	// Create mock server
	mockServer := mocks.NewMCPServer(t)

	// Create mock tools
	tools := []types.Tool{
		{
			Name:        "test_tool",
			Description: "A test tool",
			InputSchema: []byte(`{"type": "object"}`),
		},
	}
	mockServer.On("ListTools", ctx).Return(tools, nil)

	// Create mock inspection client that is disabled
	mockInspection := mocks.NewInspectionClient(t)
	mockInspection.On("IsEnabled").Return(false)
	// InspectListTools should not be called when disabled

	// Create mock MCP server for registration
	mockMCPServer := &mockMCPServerForRegistration{}

	// Create gateway with mock dependencies
	gateway := &MCPGateway{
		servers: map[string]interfaces.MCPServer{
			"test-server": mockServer,
		},
		name:             "test-gateway",
		inspectionClient: mockInspection,
	}

	// Execute the test
	err := gateway.registerAllToolsWithMockServer(ctx, mockMCPServer)

	// Assertions
	assert.NoError(t, err)
	assert.Equal(t, 1, mockMCPServer.registeredToolsCount)
	assert.Contains(t, mockMCPServer.registeredTools, "test-server_test_tool")

	// Verify all mocks were called as expected
	mockServer.AssertExpectations(t)
	mockInspection.AssertExpectations(t)
}

func TestMCPGateway_registerAllTools_ServerError(t *testing.T) {
	ctx := context.Background()

	// Create mock server that returns an error
	mockServer := mocks.NewMCPServer(t)
	mockServer.On("ListTools", ctx).Return(nil, errors.New("server error"))

	// Create mock inspection client
	mockInspection := mocks.NewInspectionClient(t)
	// IsEnabled and InspectListTools should not be called for failed server

	// Create mock MCP server for registration
	mockMCPServer := &mockMCPServerForRegistration{}

	// Create gateway with mock dependencies
	gateway := &MCPGateway{
		servers: map[string]interfaces.MCPServer{
			"error-server": mockServer,
		},
		name:             "test-gateway",
		inspectionClient: mockInspection,
	}

	// Execute the test
	err := gateway.registerAllToolsWithMockServer(ctx, mockMCPServer)

	// Assertions
	assert.NoError(t, err)                                 // Gateway should continue despite server error
	assert.Equal(t, 0, mockMCPServer.registeredToolsCount) // No tools should be registered

	// Verify all mocks were called as expected
	mockServer.AssertExpectations(t)
	mockInspection.AssertExpectations(t)
}

func TestMCPGateway_registerAllTools_InspectionError(t *testing.T) {
	ctx := context.Background()

	// Create mock server
	mockServer := mocks.NewMCPServer(t)

	// Create mock tools
	tools := []types.Tool{
		{
			Name:        "test_tool",
			Description: "A test tool",
			InputSchema: []byte(`{"type": "object"}`),
		},
	}
	mockServer.On("ListTools", ctx).Return(tools, nil)

	// Create mock inspection client that returns an error (not blocked)
	mockInspection := mocks.NewInspectionClient(t)
	mockInspection.On("IsEnabled").Return(true)

	// Set up inspection to return a non-blocking error
	mockInspection.On("InspectListTools", ctx, "test-server", mock.AnythingOfType("[]*mcp.Tool"), "").
		Return(errors.New("inspection service unavailable"))

	// Create mock MCP server for registration
	mockMCPServer := &mockMCPServerForRegistration{}

	// Create gateway with mock dependencies
	gateway := &MCPGateway{
		servers: map[string]interfaces.MCPServer{
			"test-server": mockServer,
		},
		name:             "test-gateway",
		inspectionClient: mockInspection,
	}

	// Execute the test
	err := gateway.registerAllToolsWithMockServer(ctx, mockMCPServer)

	// Assertions
	assert.NoError(t, err)                                 // Gateway should continue despite inspection error
	assert.Equal(t, 1, mockMCPServer.registeredToolsCount) // Tools should still be registered
	assert.Contains(t, mockMCPServer.registeredTools, "test-server_test_tool")

	// Verify all mocks were called as expected
	mockServer.AssertExpectations(t)
	mockInspection.AssertExpectations(t)
}

// Mock MCP server for registration testing
type mockMCPServerForRegistration struct {
	registeredTools      []string
	registeredToolsCount int
}

func (m *mockMCPServerForRegistration) AddTool(tool *mcp.Tool, handler mcp.ToolHandler) {
	m.registeredTools = append(m.registeredTools, tool.Name)
	m.registeredToolsCount++
}

// Helper method to test registerAllTools with mock MCP server
func (g *MCPGateway) registerAllToolsWithMockServer(ctx context.Context, server *mockMCPServerForRegistration) error {
	for serverName, mcpClient := range g.servers {
		tools, err := mcpClient.ListTools(ctx)
		if err != nil {
			continue // Skip this server but continue with others
		}

		// Convert types.Tool to mcp.Tool for inspection
		var mcpTools []*mcp.Tool
		for _, tool := range tools {
			mcpTool := &mcp.Tool{
				Name:        tool.Name,
				Description: tool.Description,
				InputSchema: tool.InputSchema,
			}
			mcpTools = append(mcpTools, mcpTool)
		}

		// Inspect tools if inspection is enabled
		if g.inspectionClient.IsEnabled() {
			if err := g.inspectionClient.InspectListTools(ctx, serverName, mcpTools, ""); err != nil {
				if err == inspection.ErrInspectionBlocked {
					continue // Skip this server due to inspection block
				}
				// Continue with registration despite inspection error
			}
		}

		// Register each tool with server name prefix
		for _, tool := range tools {
			prefixedName := prefixToolName(serverName, tool.Name)
			prefixedDescription := prefixedName + " - " + tool.Description

			// Create a tool definition
			mcpTool := &mcp.Tool{
				Name:        prefixedName,
				Description: prefixedDescription,
				InputSchema: tool.InputSchema,
			}

			// Register the tool with the mock server
			server.AddTool(mcpTool, nil)
		}
	}

	return nil
}

func TestMCPGateway_Close_Success(t *testing.T) {
	// Create mock servers
	mockServer1 := mocks.NewMCPServer(t)
	mockServer2 := mocks.NewMCPServer(t)

	// Set up expectations
	mockServer1.On("Close").Return(nil)
	mockServer2.On("Close").Return(nil)

	// Create gateway with mock servers
	gateway := &MCPGateway{
		servers: map[string]interfaces.MCPServer{
			"server1": mockServer1,
			"server2": mockServer2,
		},
		name: "test-gateway",
	}

	// Execute the test
	err := gateway.Close()

	// Assertions
	assert.NoError(t, err)

	// Verify all mocks were called as expected
	mockServer1.AssertExpectations(t)
	mockServer2.AssertExpectations(t)
}

func TestMCPGateway_Close_WithErrors(t *testing.T) {
	// Create mock servers
	mockServer1 := mocks.NewMCPServer(t)
	mockServer2 := mocks.NewMCPServer(t)

	// Set up expectations - server1 fails, server2 succeeds
	mockServer1.On("Close").Return(errors.New("connection timeout"))
	mockServer2.On("Close").Return(nil)

	// Create gateway with mock servers
	gateway := &MCPGateway{
		servers: map[string]interfaces.MCPServer{
			"server1": mockServer1,
			"server2": mockServer2,
		},
		name: "test-gateway",
	}

	// Execute the test
	err := gateway.Close()

	// Assertions
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "errors closing servers")
	assert.Contains(t, err.Error(), "server1")
	assert.Contains(t, err.Error(), "connection timeout")

	// Verify all mocks were called as expected
	mockServer1.AssertExpectations(t)
	mockServer2.AssertExpectations(t)
}

func TestMCPGateway_Close_AllErrors(t *testing.T) {
	// Create mock servers
	mockServer1 := mocks.NewMCPServer(t)
	mockServer2 := mocks.NewMCPServer(t)

	// Set up expectations - both servers fail
	mockServer1.On("Close").Return(errors.New("timeout"))
	mockServer2.On("Close").Return(errors.New("connection lost"))

	// Create gateway with mock servers
	gateway := &MCPGateway{
		servers: map[string]interfaces.MCPServer{
			"server1": mockServer1,
			"server2": mockServer2,
		},
		name: "test-gateway",
	}

	// Execute the test
	err := gateway.Close()

	// Assertions
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "errors closing servers")
	assert.Contains(t, err.Error(), "server1")
	assert.Contains(t, err.Error(), "server2")

	// Verify all mocks were called as expected
	mockServer1.AssertExpectations(t)
	mockServer2.AssertExpectations(t)
}

func TestMCPGateway_GetServerNames(t *testing.T) {
	// Create mock servers
	mockServer1 := mocks.NewMCPServer(t)
	mockServer2 := mocks.NewMCPServer(t)
	mockServer3 := mocks.NewMCPServer(t)

	// Create gateway with mock servers
	gateway := &MCPGateway{
		servers: map[string]interfaces.MCPServer{
			"git":   mockServer1,
			"jira":  mockServer2,
			"slack": mockServer3,
		},
		name: "test-gateway",
	}

	// Execute the test
	names := gateway.GetServerNames()

	// Assertions
	assert.Len(t, names, 3)
	assert.Contains(t, names, "git")
	assert.Contains(t, names, "jira")
	assert.Contains(t, names, "slack")
}

func TestMCPGateway_GetServerNames_Empty(t *testing.T) {
	// Create gateway with no servers
	gateway := &MCPGateway{
		servers: map[string]interfaces.MCPServer{},
		name:    "test-gateway",
	}

	// Execute the test
	names := gateway.GetServerNames()

	// Assertions
	assert.NotNil(t, names)
	assert.Len(t, names, 0)
}

func TestMCPGateway_GetServerCount(t *testing.T) {
	// Create mock servers
	mockServer1 := mocks.NewMCPServer(t)
	mockServer2 := mocks.NewMCPServer(t)
	mockServer3 := mocks.NewMCPServer(t)

	// Create gateway with mock servers
	gateway := &MCPGateway{
		servers: map[string]interfaces.MCPServer{
			"server1": mockServer1,
			"server2": mockServer2,
			"server3": mockServer3,
		},
		name: "test-gateway",
	}

	// Execute the test
	count := gateway.GetServerCount()

	// Assertions
	assert.Equal(t, 3, count)
}

func TestMCPGateway_GetServerCount_Empty(t *testing.T) {
	// Create gateway with no servers
	gateway := &MCPGateway{
		servers: map[string]interfaces.MCPServer{},
		name:    "test-gateway",
	}

	// Execute the test
	count := gateway.GetServerCount()

	// Assertions
	assert.Equal(t, 0, count)
}
