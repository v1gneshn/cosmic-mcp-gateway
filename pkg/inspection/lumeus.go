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
// For Lumeus, we send a single log entry as the request body
type InspectionRequest = UserActivityLog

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

    // Generate a single shared UUID for request/response pair (same ID for stitching)
    sharedUUID := uuid.New().String()

    // First, send a 'Request' style log to mirror Lumeus Python plugin behavior
    reqLog := c.createBaseLogEntry()
    reqLog.EventType = "Request"
    // Match Python plugin format: "list tools for mcp server: {servername}"
    reqLog.ReqPrompt = fmt.Sprintf("list tools for mcp server: %s", serverName)
    reqLog.AccessTypes = []string{"List Tool"}
    reqLog.UUID = sharedUUID // Use same UUID for stitching

    if err := c.sendInspectionRequest(ctx, reqLog); err != nil {
        // If explicitly blocked, propagate to caller so registration can be skipped
        if err == ErrInspectionBlocked {
            logger.Warn(ctx, "🚫 Lumeus BLOCKING: Tool listing blocked for %s", serverName)
            return err
        }
        // Non-blocking errors should not stop the flow
        logger.Warn(ctx, "List tools request inspection error for server %s: %v", serverName, err)
    }

    // Then, send a 'Response' style log including the discovered tools
    logEntry := c.createBaseLogEntry()
    logEntry.EventType = "Response"
    logEntry.ReqPrompt = fmt.Sprintf("MCP Server: %s, Action: 'List Tool'", serverName)
    logEntry.AccessTypes = []string{"List Tool"}
    logEntry.UUID = sharedUUID // Use same UUID for stitching

	// Format all tools into resp_prompt
	var respPrompt string
	for _, tool := range tools {
		respPrompt += c.formatToolForInspection(tool)
	}
	logEntry.RespPrompt = &respPrompt

    // Send inspection request (single log payload)
    return c.sendInspectionRequest(ctx, logEntry)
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
func (c *LumeusClient) sendInspectionRequest(ctx context.Context, log UserActivityLog) error {
    // Build the request payload as a single log entry
    request := InspectionRequest(log)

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

    // Generate a single shared UUID for request/response pair (same ID for stitching)
    sharedUUID := uuid.New().String()

    // First, send the request log matching Python plugin format exactly
    reqLog := c.createBaseLogEntry()
    reqLog.EventType = "Request"
    reqLog.UUID = sharedUUID // Use same UUID for stitching
    reqLog.AccessTypes = []string{"Call Tool"}

    // Format request prompt to match lumeus-gateway format exactly
    reqPrompt := fmt.Sprintf("MCP Server : %s\nResource name : %s", serverName, toolName)

    // Add formatted parameters exactly like lumeus-gateway Python plugin
    if request != nil && len(request.Params.Arguments) > 0 {
        var args map[string]interface{}
        if err := json.Unmarshal(request.Params.Arguments, &args); err == nil && len(args) > 0 {
            reqPrompt += "\nParameters:"
            for paramName, paramValue := range args {
                // Convert complex values to string representation exactly like Python
                var paramStr string
                switch v := paramValue.(type) {
                case map[string]interface{}, []interface{}:
                    paramStr = fmt.Sprintf("%v", v)
                default:
                    paramStr = fmt.Sprintf("%v", v)
                }
                reqPrompt += fmt.Sprintf("\n\t%s: %s", paramName, paramStr)
            }
        } else {
            reqPrompt += "\nParameters:\n\tNone"
        }
    } else {
        reqPrompt += "\nParameters:\n\tNone"
    }

    reqLog.ReqPrompt = reqPrompt

    // Send request log
    if err := c.sendInspectionRequest(ctx, reqLog); err != nil {
        if err == ErrInspectionBlocked {
            logger.Warn(ctx, "🚫 Lumeus BLOCKING: Tool call blocked for %s/%s", serverName, toolName)
            return err
        }
        logger.Warn(ctx, "Tool call request inspection error for %s/%s: %v", serverName, toolName, err)
    }

    // Then send response log if response is present (matching Python plugin exactly)
    if response != nil {
        respLog := c.createBaseLogEntry()
        respLog.EventType = "Response"
        respLog.UUID = sharedUUID // Use same UUID for stitching
        respLog.ReqPrompt = "MCP server response"  // Matches Python plugin line 186
        respLog.AccessTypes = []string{"Call Tool"}

        // Extract response content using the same approach as Python plugin
        resp := "test" // Default fallback like Python plugin line 170

        // Try to extract meaningful body content first (like Python plugin extract_body_content)
        bodies := make([]string, 0)
        for _, content := range response.Content {
            switch cval := content.(type) {
            case *mcp.TextContent:
                text := strings.TrimSpace(cval.Text)
                if text != "" {
                    // Try to parse as JSON and extract body fields like Python plugin
                    if extractedBodies := extractBodiesFromText(text); len(extractedBodies) > 0 {
                        bodies = append(bodies, extractedBodies...)
                    } else {
                        // Use raw text if no body fields found
                        bodies = append(bodies, text)
                    }
                }
            case *mcp.ImageContent:
                bodies = append(bodies, "[Image Content]")
            default:
                // Fallback to string representation
                bodies = append(bodies, fmt.Sprintf("%v", content))
            }
        }

        // Join multiple body values with separators like Python plugin (line 175)
        if len(bodies) > 0 {
            resp = strings.Join(bodies, "\n---\n")
        }

        respLog.RespPrompt = &resp

        // Send response log
        if err := c.sendInspectionRequest(ctx, respLog); err != nil {
            logger.Warn(ctx, "Tool call response inspection error for %s/%s: %v", serverName, toolName, err)
        }
    }

    logger.Debug(ctx, "=== LUMEUS TOOL CALL INSPECTION END ===")
    return nil
}

// extractBodiesFromText attempts to parse text as JSON and extract useful body fields,
// mirroring the Python plugin heuristics. Falls back to no extraction if not JSON.
func extractBodiesFromText(text string) []string {
    text = strings.TrimSpace(text)
    if text == "" {
        return nil
    }
    var parsed interface{}
    if err := json.Unmarshal([]byte(text), &parsed); err != nil {
        // Not JSON
        return nil
    }
    return extractBodiesFromParsed(parsed)
}

// extractBodiesFromParsed extracts body strings from common API shapes
func extractBodiesFromParsed(parsed interface{}) []string {
    bodies := make([]string, 0)
    switch v := parsed.(type) {
    case map[string]interface{}:
        // Pattern: {"issues": [{"body": "..."}]}
        if issues, ok := v["issues"].([]interface{}); ok {
            for _, it := range issues {
                if m, ok := it.(map[string]interface{}); ok {
                    if body, ok := m["body"].(string); ok && strings.TrimSpace(body) != "" {
                        bodies = append(bodies, body)
                    }
                }
            }
        } else if items, ok := v["items"].([]interface{}); ok {
            for _, it := range items {
                if m, ok := it.(map[string]interface{}); ok {
                    if body, ok := m["body"].(string); ok && strings.TrimSpace(body) != "" {
                        bodies = append(bodies, body)
                    }
                }
            }
        } else if body, ok := v["body"].(string); ok && strings.TrimSpace(body) != "" {
            bodies = append(bodies, body)
        }
    case []interface{}:
        for _, it := range v {
            if m, ok := it.(map[string]interface{}); ok {
                if body, ok := m["body"].(string); ok && strings.TrimSpace(body) != "" {
                    bodies = append(bodies, body)
                }
            }
        }
    }
    return bodies
}