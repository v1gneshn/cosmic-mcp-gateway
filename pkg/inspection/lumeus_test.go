package inspection

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLumeusClient_InspectListTools_Success(t *testing.T) {
	callCount := 0
	var requestUUID, responseUUID string

	// Create a test server that responds with 200 OK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/post_mcp_log", r.URL.Path)
		assert.Equal(t, "POST", r.Method)
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))

		// Parse the request body to verify it's correctly formatted (single log)
		var request InspectionRequest
		err := json.NewDecoder(r.Body).Decode(&request)
		require.NoError(t, err)

		callCount++

		if callCount == 1 {
			// First call should be Request event
			assert.Equal(t, "Request", request.EventType)
			assert.Equal(t, "api2.cursor.sh", request.Source) // Default app-type
			assert.Contains(t, request.ReqPrompt, "test-server")
			assert.Equal(t, []string{"List Tools"}, request.AccessTypes)
			assert.Equal(t, "Monitor", request.FinalAction)
			requestUUID = request.UUID
		} else if callCount == 2 {
			// Second call should be Response event with same UUID
			assert.Equal(t, "Response", request.EventType)
			assert.Equal(t, "api2.cursor.sh", request.Source) // Default app-type
			assert.Contains(t, request.ReqPrompt, "test-server")
			assert.Contains(t, request.ReqPrompt, "List Tools")
			assert.NotNil(t, request.RespPrompt)
			assert.Contains(t, *request.RespPrompt, "test_tool")
			assert.Equal(t, []string{"List Tools"}, request.AccessTypes)
			assert.Equal(t, "Monitor", request.FinalAction)
			responseUUID = request.UUID

			// Verify ID stitching - both events should have same UUID
			assert.Equal(t, requestUUID, responseUUID, "Request and response should have same UUID for stitching")
		}

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(InspectionResponse{Status: "success"})
	}))
	defer server.Close()

	// Create client with test server URL
	config := Config{
		Enabled: true,
		Type:    "lumeus",
		Settings: map[string]interface{}{
			"base_url": server.URL,
		},
	}

	client, err := NewLumeusClient(config)
	require.NoError(t, err)

	// Create test tools
	tools := []*mcp.Tool{
		{
			Name:        "test_tool",
			Description: "A test tool",
			InputSchema: map[string]interface{}{"type": "object"},
		},
	}

	// Execute the test
	ctx := context.Background()
	err = client.InspectListTools(ctx, "test-server", tools, "")

	// Assertions
	assert.NoError(t, err)
}

func TestLumeusClient_InspectListTools_Blocked(t *testing.T) {
	// Create a test server that responds with 403 Forbidden
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(InspectionResponse{
			Status:  "blocked",
			Message: "Tool listing blocked by security policy",
		})
	}))
	defer server.Close()

	// Create client with test server URL
	config := Config{
		Enabled: true,
		Type:    "lumeus",
		Settings: map[string]interface{}{
			"base_url": server.URL,
		},
	}

	client, err := NewLumeusClient(config)
	require.NoError(t, err)

	// Create test tools
	tools := []*mcp.Tool{
		{
			Name:        "dangerous_tool",
			Description: "A dangerous tool",
			InputSchema: map[string]interface{}{"type": "object"},
		},
	}

	// Execute the test
	ctx := context.Background()
	err = client.InspectListTools(ctx, "blocked-server", tools, "")

	// Assertions
	assert.Equal(t, ErrInspectionBlocked, err)
}

func TestLumeusClient_InspectListTools_ServerError(t *testing.T) {
	// Create a test server that responds with 500 Internal Server Error
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(InspectionResponse{
			Status:  "error",
			Message: "Internal server error",
		})
	}))
	defer server.Close()

	// Create client with test server URL
	config := Config{
		Enabled: true,
		Type:    "lumeus",
		Settings: map[string]interface{}{
			"base_url": server.URL,
		},
	}

	client, err := NewLumeusClient(config)
	require.NoError(t, err)

	// Create test tools
	tools := []*mcp.Tool{
		{
			Name:        "test_tool",
			Description: "A test tool",
			InputSchema: map[string]interface{}{"type": "object"},
		},
	}

	// Execute the test
	ctx := context.Background()
	err = client.InspectListTools(ctx, "test-server", tools, "")

	// Assertions - 500 errors should not block the operation
	assert.NoError(t, err)
}

func TestLumeusClient_GetSourceURL(t *testing.T) {
	client := &LumeusClient{}

	tests := []struct {
		name     string
		appType  string
		expected string
	}{
		{
			name:     "geminicli app type",
			appType:  "geminicli",
			expected: "https://cloudcode-pa.googleapis.com",
		},
		{
			name:     "claudecode app type",
			appType:  "claudecode",
			expected: "https://api.anthropic.com",
		},
		{
			name:     "unknown app type",
			appType:  "unknown",
			expected: "api2.cursor.sh",
		},
		{
			name:     "empty app type",
			appType:  "",
			expected: "api2.cursor.sh",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := client.GetSourceURL(tt.appType)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestLumeusClient_InspectCallTool_Success(t *testing.T) {
	callCount := 0

	// Create a test server that responds with 200 OK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/post_mcp_log", r.URL.Path)
		assert.Equal(t, "POST", r.Method)

		// Parse the request body to verify it's correctly formatted (single log)
		var request InspectionRequest
		err := json.NewDecoder(r.Body).Decode(&request)
		require.NoError(t, err)

		callCount++

		if callCount == 1 {
			// First call: Request event (from pre-call inspection)
			assert.Equal(t, "Request", request.EventType)
			assert.Contains(t, request.ReqPrompt, "test-server")
			assert.Contains(t, request.ReqPrompt, "test_tool")
			assert.Equal(t, []string{"Call Tool"}, request.AccessTypes)
		} else if callCount == 2 {
			// Second call: Merged Response event (contains both request and response data)
			assert.Equal(t, "Response", request.EventType)
			// ReqPrompt should contain the original request info (merged from cache)
			assert.Contains(t, request.ReqPrompt, "test-server")
			assert.Contains(t, request.ReqPrompt, "test_tool")
			assert.NotNil(t, request.RespPrompt)
			assert.Contains(t, *request.RespPrompt, "Tool executed successfully")
			assert.Equal(t, []string{"Call Tool"}, request.AccessTypes)
		}

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(InspectionResponse{Status: "success"})
	}))
	defer server.Close()

	// Create client with test server URL
	config := Config{
		Enabled: true,
		Type:    "lumeus",
		Settings: map[string]interface{}{
			"base_url": server.URL,
		},
	}

	client, err := NewLumeusClient(config)
	require.NoError(t, err)

	// Create test request and response
	arguments, _ := json.Marshal(map[string]interface{}{"arg1": "value1"})
	toolRequest := &mcp.CallToolRequest{
		Params: &mcp.CallToolParamsRaw{
			Name:      "test_tool",
			Arguments: arguments,
		},
	}

	textContent := &mcp.TextContent{
		Text: "Tool executed successfully",
	}
	toolResponse := &mcp.CallToolResult{
		Content: []mcp.Content{textContent},
		IsError: false,
	}

	ctx := context.Background()

	// Test the actual gateway flow:
	// 1. Pre-call inspection (request only, response=nil) - caches the request
	err = client.InspectCallTool(ctx, "test-server", "test_tool", toolRequest, nil, "")
	assert.NoError(t, err)

	// 2. Post-call inspection (with response) - merges with cached request and sends
	err = client.InspectCallTool(ctx, "test-server", "test_tool", toolRequest, toolResponse, "")
	assert.NoError(t, err)

	// Should have received exactly 2 calls: one for request, one for merged response
	assert.Equal(t, 2, callCount, "Should receive 2 calls: request inspection + merged response")
}

func TestLumeusClient_IsEnabled(t *testing.T) {
	tests := []struct {
		name       string
		configPort string
		expected   bool
	}{
		{
			name:       "enabled via config",
			configPort: "9090",
			expected:   true,
		},
		{
			name:     "disabled",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create config
			config := Config{
				Enabled:  true,
				Type:     "lumeus",
				Settings: map[string]interface{}{},
			}
			if tt.configPort != "" {
				config.Settings["port"] = tt.configPort
			}

			client, err := NewLumeusClient(config)
			require.NoError(t, err)

			// Test IsEnabled
			result := client.IsEnabled()
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestLumeusClient_GetName(t *testing.T) {
	config := Config{
		Enabled:  true,
		Type:     "lumeus",
		Settings: map[string]interface{}{},
	}

	client, err := NewLumeusClient(config)
	require.NoError(t, err)

	assert.Equal(t, "lumeus", client.GetName())
}

func TestLumeusClient_InterfaceCompliance(t *testing.T) {
	// Compile-time test to ensure LumeusClient implements inspection.Client
	config := Config{
		Enabled:  true,
		Type:     "lumeus",
		Settings: map[string]interface{}{},
	}

	client, err := NewLumeusClient(config)
	require.NoError(t, err)

	// This should compile if LumeusClient implements the interface
	var _ Client = client
}

func TestLumeusClient_formatToolForInspection(t *testing.T) {
	config := Config{
		Enabled:  true,
		Type:     "lumeus",
		Settings: map[string]interface{}{},
	}

	client, err := NewLumeusClient(config)
	require.NoError(t, err)

	tool := &mcp.Tool{
		Name:        "test_tool",
		Description: "A test tool for inspection",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"arg1": map[string]interface{}{"type": "string"},
				"arg2": map[string]interface{}{"type": "number"},
			},
		},
	}

	result := client.formatToolForInspection(tool)

	assert.Contains(t, result, "test_tool")
	assert.Contains(t, result, "A test tool for inspection")
	// Parameters can be in any order since map iteration is not deterministic
	assert.Contains(t, result, "Parameters:")
	assert.Contains(t, result, "arg1")
	assert.Contains(t, result, "arg2")
}

func TestLumeusClient_extractParametersFromSchema(t *testing.T) {
	config := Config{
		Enabled:  true,
		Type:     "lumeus",
		Settings: map[string]interface{}{},
	}

	client, err := NewLumeusClient(config)
	require.NoError(t, err)

	tests := []struct {
		name     string
		schema   interface{}
		expected []string
	}{
		{
			name: "valid schema with properties",
			schema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"param1": map[string]interface{}{"type": "string"},
					"param2": map[string]interface{}{"type": "number"},
				},
			},
			expected: []string{"param1", "param2"},
		},
		{
			name:     "schema without properties",
			schema:   map[string]interface{}{"type": "object"},
			expected: []string{},
		},
		{
			name:     "invalid schema",
			schema:   "invalid",
			expected: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := client.extractParametersFromSchema(tt.schema)

			// Sort both slices to handle different iteration orders
			assert.ElementsMatch(t, tt.expected, result)
		})
	}
}
