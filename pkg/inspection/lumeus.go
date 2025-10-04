package inspection

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/okulis/cosmic-mcp-gateway/pkg/interfaces"
	"github.com/okulis/cosmic-mcp-gateway/pkg/logger"
)

// Compile-time check to ensure LumeusClient implements interfaces.InspectionClient
var _ interfaces.InspectionClient = (*LumeusClient)(nil)

// LumeusClient handles communication with the Lumeus backend inspection endpoint
type LumeusClient struct {
	baseURL    string
	httpClient *http.Client
	hostname   string
}

// UserActivityLog represents the structure expected by the backend endpoint
type UserActivityLog struct {
	// Core identification (Always Present)
	UUID      string `json:"uuid"`
	EventType string `json:"event_type"` // "Request" | "Response"
	Source    string `json:"source"`     // Fixed: "api2.cursor.sh"

	// Content data (Variable by Event Type)
	ReqPrompt  string  `json:"req_prompt"`            // Formatted request content (always present)
	RespPrompt *string `json:"resp_prompt,omitempty"` // Response content (null for Request events)

	// Security context (AI Analysis Fields)
	FinalAction             string   `json:"final_action"`              // "Monitor" | "deny"
	FirewallPolicyApplied   bool     `json:"firewall_policy_applied"`   // Guardrail enforcement status
	AccessTypes             []string `json:"access_types"`              // Operation type classification
	Detections              []string `json:"detections,omitempty"`      // Security threat indicators

	// System metadata
	Host  string `json:"host"`  // System hostname
	Model string `json:"model"` // Fixed: "gpt4o"

	// Schema-required null fields (Legacy Compatibility)
	Temperature               *float64      `json:"temperature"`
	PromptTokens              *int          `json:"prompt_tokens"`
	CompletionTokens          *int          `json:"completion_tokens"`
	Filename                  *string       `json:"filename"`
	Vendor                    *string       `json:"vendor"`
	LogAction                 int           `json:"logAction"`
	Serial                    *string       `json:"serial"`
	UserProviderType          *string       `json:"user_provider_type"`
	ActivityAdditionalDetails []interface{} `json:"activity_additional_details"`
}

// InspectionRequest represents the complete request to the inspection endpoint
type InspectionRequest struct {
	UserActivityLogs []UserActivityLog `json:"user_activity_logs"`
}

// InspectionResponse represents the response from the inspection endpoint
type InspectionResponse struct {
	Status  string `json:"status,omitempty"`
	Message string `json:"message,omitempty"`
}

// NewLumeusClient creates a new Lumeus inspection client
func NewLumeusClient(config Config) (*LumeusClient, error) {
	// Get callback port from environment variable or config
	port := os.Getenv("LUMEUS_CALLBACK_PORT")
	if port == "" {
		if portVal, ok := config.Settings["port"].(string); ok {
			port = portVal
		} else {
			port = "8080"
		}
	}

	// Get hostname
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}

	baseURL := fmt.Sprintf("http://localhost:%s", port)
	if urlVal, ok := config.Settings["base_url"].(string); ok {
		baseURL = urlVal
	}

	return &LumeusClient{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
		hostname: hostname,
	}, nil
}

// InspectListTools inspects a list tools response
func (c *LumeusClient) InspectListTools(ctx context.Context, serverName string, tools []*mcp.Tool) error {
	logger.Debug(ctx, "Inspecting list tools response for server: %s, tools count: %d", serverName, len(tools))

	// Create a single log entry for all tools
	logEntry := c.createBaseLogEntry()
	logEntry.EventType = "Response"
	logEntry.ReqPrompt = fmt.Sprintf("MCP Server: %s, Action: 'List Tool'", serverName)
	logEntry.AccessTypes = []string{"List Tool"}

	// Format all tools into resp_prompt
	var respPrompt string
	for _, tool := range tools {
		respPrompt += c.formatToolForInspection(tool)
	}
	logEntry.RespPrompt = &respPrompt

	// Send inspection request
	return c.sendInspectionRequest(ctx, []UserActivityLog{logEntry})
}

// formatToolForInspection formats a single tool for inspection
func (c *LumeusClient) formatToolForInspection(tool *mcp.Tool) string {
	result := fmt.Sprintf("Tool: %s\nDescription: %s\n", tool.Name, tool.Description)

	// Extract parameters from input schema
	if tool.InputSchema != nil {
		params := c.extractParametersFromSchema(tool.InputSchema)
		if len(params) > 0 {
			result += fmt.Sprintf("Parameters: %s\n", strings.Join(params, ", "))
		}
	}

	result += "\n"
	return result
}

// extractParametersFromSchema extracts parameter names from the tool's input schema
func (c *LumeusClient) extractParametersFromSchema(schema interface{}) []string {
	var params []string

	// Convert schema to map for processing
	schemaBytes, err := json.Marshal(schema)
	if err != nil {
		return params
	}

	var schemaMap map[string]interface{}
	if err := json.Unmarshal(schemaBytes, &schemaMap); err != nil {
		return params
	}

	// Extract properties if it's a JSON schema
	if properties, ok := schemaMap["properties"].(map[string]interface{}); ok {
		for paramName := range properties {
			params = append(params, paramName)
		}
	}

	return params
}

// createBaseLogEntry creates a base log entry with common fields
func (c *LumeusClient) createBaseLogEntry() UserActivityLog {
	return UserActivityLog{
		UUID:                      uuid.New().String(),
		Source:                    "api2.cursor.sh",
		FinalAction:               "Monitor",
		FirewallPolicyApplied:     false,
		Host:                      c.hostname,
		Model:                     "gpt4o",
		Temperature:               nil,
		PromptTokens:              nil,
		CompletionTokens:          nil,
		Filename:                  nil,
		Vendor:                    nil,
		LogAction:                 0,
		Serial:                    nil,
		UserProviderType:          nil,
		ActivityAdditionalDetails: []interface{}{},
		Detections:                []string{},
	}
}

// sendInspectionRequest sends the inspection request to the backend
func (c *LumeusClient) sendInspectionRequest(ctx context.Context, logs []UserActivityLog) error {
	request := InspectionRequest{
		UserActivityLogs: logs,
	}

	// Marshal request to JSON
	requestBody, err := json.Marshal(request)
	if err != nil {
		logger.Error(ctx, "Failed to marshal inspection request: %v", err)
		return fmt.Errorf("failed to marshal inspection request: %w", err)
	}

	// Create HTTP request
	url := fmt.Sprintf("%s/post_mcp_log", c.baseURL)
	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(requestBody))
	if err != nil {
		logger.Error(ctx, "Failed to create HTTP request: %v", err)
		return fmt.Errorf("failed to create HTTP request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")

	logger.Debug(ctx, "Sending inspection request to: %s", url)

	// Send request
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		logger.Error(ctx, "Failed to send inspection request: %v", err)
		return fmt.Errorf("failed to send inspection request: %w", err)
	}
	defer resp.Body.Close()

	// Handle response
	switch resp.StatusCode {
	case http.StatusOK:
		logger.Debug(ctx, "Inspection request successful (200)")
		return nil
	case http.StatusForbidden:
		logger.Warn(ctx, "Inspection request blocked (403)")
		return ErrInspectionBlocked
	case http.StatusInternalServerError:
		logger.Warn(ctx, "Inspection service error (500), continuing")
		return nil
	default:
		logger.Error(ctx, "Unexpected inspection response status: %d", resp.StatusCode)
		return fmt.Errorf("unexpected response status: %d", resp.StatusCode)
	}
}

// IsEnabled checks if inspection is enabled (callback port is set)
func (c *LumeusClient) IsEnabled() bool {
	return os.Getenv("LUMEUS_CALLBACK_PORT") != ""
}

// GetName returns the name of this inspection client
func (c *LumeusClient) GetName() string {
	return "lumeus"
}

// InspectCallTool inspects a tool call request and response
func (c *LumeusClient) InspectCallTool(ctx context.Context, serverName string, toolName string, request *mcp.CallToolRequest, response *mcp.CallToolResult) error {
	logger.Debug(ctx, "Inspecting tool call for server: %s, tool: %s", serverName, toolName)

	// Create log entry for tool call
	logEntry := c.createBaseLogEntry()
	logEntry.EventType = "Request"
	logEntry.ReqPrompt = fmt.Sprintf("MCP Server: %s, Tool: %s", serverName, toolName)
	logEntry.AccessTypes = []string{"Tool Call"}

	// Add request arguments if present
	if request != nil && len(request.Params.Arguments) > 0 {
		var args map[string]interface{}
		if err := json.Unmarshal(request.Params.Arguments, &args); err == nil {
			argsJSON, _ := json.Marshal(args)
			logEntry.ReqPrompt += fmt.Sprintf(", Arguments: %s", string(argsJSON))
		}
	}

	// Add response if present
	if response != nil {
		var respContent string
		if response.IsError {
			respContent = "Error: "
		}
		for i, content := range response.Content {
			if i > 0 {
				respContent += "\n"
			}
			// Handle different content types
			switch c := content.(type) {
			case *mcp.TextContent:
				respContent += c.Text
			case *mcp.ImageContent:
				respContent += "[Image Content]"
			default:
				contentJSON, _ := json.Marshal(content)
				respContent += string(contentJSON)
			}
		}
		logEntry.RespPrompt = &respContent
		logEntry.EventType = "Response"
	}

	// Send inspection request
	logger.Debug(ctx, "Sending tool call inspection request")
	err := c.sendInspectionRequest(ctx, []UserActivityLog{logEntry})
	logger.Debug(ctx, "=== LUMEUS TOOL CALL INSPECTION END (error: %v) ===", err)
	return err
}