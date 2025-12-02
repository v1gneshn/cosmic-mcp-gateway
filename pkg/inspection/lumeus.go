package inspection

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/okulis/cosmic-mcp-gateway/pkg/logger"
)

// Cache configuration constants
const (
	cacheCleanupInterval = 1 * time.Minute
	cacheEntryTTL        = 5 * time.Minute
	cacheMatchWindow     = 30 * time.Second
)

// CacheEntry represents a cached MCP event
type CacheEntry struct {
	UUID      string
	Log       *UserActivityLog
	Timestamp time.Time
}

// cacheKey creates a composite key for O(1) cache lookups
func cacheKey(serverName, toolName string) string {
	return fmt.Sprintf("%s::%s", serverName, toolName)
}

var (
	// Primary cache: serverName::toolName -> CacheEntry for O(1) lookup
	mcpEventCache = make(map[string]*CacheEntry)
	cacheMutex    sync.RWMutex
	cleanupOnce   sync.Once
	cleanupCancel context.CancelFunc
)

// startCacheCleanup starts a background goroutine to clean up stale cache entries
func startCacheCleanup(ctx context.Context) {
	cleanupOnce.Do(func() {
		// Create a cancellable context for graceful shutdown
		cleanupCtx, cancel := context.WithCancel(ctx)
		cleanupCancel = cancel

		go func() {
			ticker := time.NewTicker(cacheCleanupInterval)
			defer ticker.Stop()

			for {
				select {
				case <-cleanupCtx.Done():
					return
				case <-ticker.C:
					// Minimize lock contention: collect stale keys first, then delete
					now := time.Now()
					var staleKeys []string

					// Read lock to collect stale keys
					cacheMutex.RLock()
					for key, entry := range mcpEventCache {
						if now.Sub(entry.Timestamp) > cacheEntryTTL {
							staleKeys = append(staleKeys, key)
						}
					}
					cacheMutex.RUnlock()

					// Write lock only for deletion
					if len(staleKeys) > 0 {
						cacheMutex.Lock()
						for _, key := range staleKeys {
							// Double-check entry still exists and is stale (could have been updated)
							if entry, exists := mcpEventCache[key]; exists && now.Sub(entry.Timestamp) > cacheEntryTTL {
								logger.Debug(cleanupCtx, "Cleaning up stale cache entry: %s", key)
								delete(mcpEventCache, key)
							}
						}
						cacheMutex.Unlock()
					}
				}
			}
		}()
	})
}

// stopCacheCleanup stops the background cleanup goroutine gracefully
func stopCacheCleanup() {
	if cleanupCancel != nil {
		cleanupCancel()
	}
}

// GetSourceURL returns the appropriate source URL based on app-type
func (c *LumeusClient) GetSourceURL(appType string) string {
	switch appType {
	case "geminicli":
		return "https://cloudcode-pa.googleapis.com"
	case "claudecode":
		return "https://api.anthropic.com"
	case "codex":
		return "https://chatgpt.com/backend-api/codex"
	default:
		return "api2.cursor.sh" // Default fallback
	}
}

// LumeusClient handles communication with the Lumeus backend inspection endpoint
type LumeusClient struct {
	baseURL    string
	httpClient *http.Client
	hostname   string
	port       string // Store the port to check if inspection is enabled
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
	FinalAction           string   `json:"final_action"`            // "Monitor" | "deny"
	FirewallPolicyApplied bool     `json:"firewall_policy_applied"` // Guardrail enforcement status
	AccessTypes           []string `json:"access_types"`            // Operation type classification
	Detections            []string `json:"detections,omitempty"`    // Security threat indicators

	// System metadata
	Host      string `json:"host"`                 // System hostname
	Model     string `json:"model"`                // Fixed: "gpt4o"
	MCPServer string `json:"mcp_server,omitempty"` // MCP Server name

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
	// Get callback port from config settings
	port := ""
	if portVal, ok := config.Settings["port"].(string); ok {
		port = portVal
	}

	// Get hostname
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}

	// Determine baseURL: prioritize config override, then fall back to port-based URL
	var baseURL string
	if urlVal, ok := config.Settings["base_url"].(string); ok {
		baseURL = urlVal
	} else if port != "" {
		baseURL = fmt.Sprintf("http://localhost:%s", port)
	}

	// Start cache cleanup goroutine
	startCacheCleanup(context.Background())

	return &LumeusClient{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
		hostname: hostname,
		port:     port,
	}, nil
}

// InspectListTools inspects a list tools response
func (c *LumeusClient) InspectListTools(ctx context.Context, serverName string, tools []*mcp.Tool, appType string) error {
	logger.Debug(ctx, "Inspecting list tools response for server: %s, tools count: %d", serverName, len(tools))

	// Generate a single shared UUID for request/response pair (same ID for stitching)
	sharedUUID := uuid.New().String()

	// First, send a 'Request' style log to mirror Lumeus Python plugin behavior
	reqLog := UserActivityLog{
		UUID:                      sharedUUID,
		EventType:                 "Request",
		Source:                    c.GetSourceURL(appType),
		ReqPrompt:                 fmt.Sprintf("list tools for mcp server: %s", serverName),
		AccessTypes:               []string{"List Tool"},
		FinalAction:               "Monitor",
		FirewallPolicyApplied:     false,
		Host:                      c.hostname,
		MCPServer:                 serverName,
		ActivityAdditionalDetails: []interface{}{},
		Detections:                []string{},
	}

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
	logEntry := UserActivityLog{
		UUID:                      sharedUUID,
		EventType:                 "Response",
		Source:                    c.GetSourceURL(appType),
		ReqPrompt:                 fmt.Sprintf("MCP Server: %s, Action: 'List Tool'", serverName),
		AccessTypes:               []string{"List Tool"},
		FinalAction:               "Monitor",
		FirewallPolicyApplied:     false,
		Host:                      c.hostname,
		MCPServer:                 serverName,
		ActivityAdditionalDetails: []interface{}{},
		Detections:                []string{},
	}

	// Format all tools into resp_prompt
	var respPrompt string
	for _, tool := range tools {
		respPrompt += c.formatToolForInspection(tool)
	}
	logEntry.RespPrompt = &respPrompt

	// Send inspection request (single log payload)
	if err := c.sendInspectionRequest(ctx, logEntry); err != nil {
		if err == ErrInspectionBlocked {
			logger.Warn(ctx, "🚫 Lumeus BLOCKING: Tool listing response blocked for %s", serverName)
			return err
		}
		logger.Warn(ctx, "Tool listing response inspection error for server %s: %v", serverName, err)
	}
	return nil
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

	// Log ZTA payload being sent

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
	return c.port != ""
}

// GetName returns the name of this inspection client
func (c *LumeusClient) GetName() string {
	return "lumeus"
}

// InspectCallTool inspects a tool call request and response
func (c *LumeusClient) InspectCallTool(ctx context.Context, serverName string, toolName string, request *mcp.CallToolRequest, response *mcp.CallToolResult, appType string) error {
	logger.Debug(ctx, "Inspecting tool call for server: %s, tool: %s", serverName, toolName)

	// Create composite key for O(1) cache lookup
	key := cacheKey(serverName, toolName)

	// If response is nil, this is the request phase
	if response == nil {
		// Generate UUID for this request
		sharedUUID := uuid.New().String()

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

		reqLog := UserActivityLog{
			UUID:                      sharedUUID,
			EventType:                 "Request",
			Source:                    c.GetSourceURL(appType),
			AccessTypes:               []string{"Call Tool"},
			FinalAction:               "Monitor",
			FirewallPolicyApplied:     false,
			Host:                      c.hostname,
			MCPServer:                 serverName,
			ActivityAdditionalDetails: []interface{}{},
			Detections:                []string{},
			ReqPrompt:                 reqPrompt,
		}

		// Send request log to check if it should be blocked
		if err := c.sendInspectionRequest(ctx, reqLog); err != nil {
			if err == ErrInspectionBlocked {
				logger.Warn(ctx, "🚫 Lumeus BLOCKING: Tool call blocked for %s/%s", serverName, toolName)
				return err
			}
			logger.Warn(ctx, "Tool call request inspection error for %s/%s: %v", serverName, toolName, err)
		}

		// Cache the request log for merging with response later using composite key
		// Blocked requests already returned early above, so we only cache allowed requests
		cacheMutex.Lock()
		mcpEventCache[key] = &CacheEntry{
			UUID:      sharedUUID,
			Log:       &reqLog,
			Timestamp: time.Now(),
		}
		cacheMutex.Unlock()
		logger.Debug(ctx, "Cached request log with key: %s, UUID: %s", key, sharedUUID)

		return nil
	}

	// This is the response phase - try to find cached request using composite key for O(1) lookup
	cacheMutex.RLock()
	cachedEntry, exists := mcpEventCache[key]
	cacheMutex.RUnlock()

	if exists && cachedEntry != nil {
		// Verify the cached entry is still recent (within match window)
		if time.Since(cachedEntry.Timestamp) > cacheMatchWindow {
			logger.Warn(ctx, "Cached request for %s/%s is stale (age: %v), sending response as standalone", 
				serverName, toolName, time.Since(cachedEntry.Timestamp))
			exists = false
		}
	}

	if exists && cachedEntry != nil {
		// Merge response data with cached request
		logger.Debug(ctx, "Found cached request, merging with response for %s/%s (UUID: %s)", 
			serverName, toolName, cachedEntry.UUID)

		// Extract response content
		resp := "test" // Default fallback
		if bodies := extractBodyContentFromResponse(response); len(bodies) > 0 {
			resp = strings.Join(bodies, "\n---\n")
		}

		// Update the cached log with response data
		cachedEntry.Log.RespPrompt = &resp
		cachedEntry.Log.EventType = "Response" // Change event type to Response for the merged log

		// Send the merged log
		if err := c.sendInspectionRequest(ctx, *cachedEntry.Log); err != nil {
			if err == ErrInspectionBlocked {
				logger.Warn(ctx, "🚫 Lumeus BLOCKING: Response blocked for %s/%s", serverName, toolName)
				// Don't delete from cache on error - let cleanup handle it
				return err
			}
			logger.Warn(ctx, "Tool call merged log inspection error for %s/%s: %v", serverName, toolName, err)
			// Don't delete from cache on error - let cleanup handle it or retry may be possible
		} else {
			// Only delete from cache after successful send
			cacheMutex.Lock()
			delete(mcpEventCache, key)
			cacheMutex.Unlock()
			logger.Debug(ctx, "Successfully sent merged log and removed from cache: %s", key)
		}
	} else {
		// No cached request found - this shouldn't normally happen, but send response as standalone
		logger.Warn(ctx, "No cached request found for %s/%s, sending response as standalone", serverName, toolName)

		sharedUUID := uuid.New().String()
		resp := "test"
		if bodies := extractBodyContentFromResponse(response); len(bodies) > 0 {
			resp = strings.Join(bodies, "\n---\n")
		}

		respLog := UserActivityLog{
			UUID:                      sharedUUID,
			EventType:                 "Response",
			Source:                    c.GetSourceURL(appType),
			ReqPrompt:                 "MCP server response",
			RespPrompt:                &resp,
			AccessTypes:               []string{"Call Tool"},
			FinalAction:               "Monitor",
			FirewallPolicyApplied:     false,
			Host:                      c.hostname,
			MCPServer:                 serverName,
			ActivityAdditionalDetails: []interface{}{},
			Detections:                []string{},
		}

		if err := c.sendInspectionRequest(ctx, respLog); err != nil {
			if err == ErrInspectionBlocked {
				logger.Warn(ctx, "🚫 Lumeus BLOCKING: Response blocked for %s/%s", serverName, toolName)
				return err
			}
			logger.Warn(ctx, "Tool call response inspection error for %s/%s: %v", serverName, toolName, err)
		}
	}

	logger.Debug(ctx, "=== LUMEUS TOOL CALL INSPECTION END ===")
	return nil
}

// InspectListResources inspects a list resources response
func (c *LumeusClient) InspectListResources(ctx context.Context, serverName string, resources []*mcp.Resource, appType string) error {
	logger.Debug(ctx, "Inspecting list resources for server: %s", serverName)

	// Generate a single shared UUID for request/response pair
	sharedUUID := uuid.New().String()

	// First, send the request log
	reqLog := UserActivityLog{
		UUID:                      sharedUUID,
		EventType:                 "Request",
		Source:                    c.GetSourceURL(appType),
		ReqPrompt:                 fmt.Sprintf("list resources for mcp server: %s", serverName),
		AccessTypes:               []string{"List Resources"},
		FinalAction:               "Monitor",
		FirewallPolicyApplied:     false,
		Host:                      c.hostname,
		MCPServer:                 serverName,
		ActivityAdditionalDetails: []interface{}{},
		Detections:                []string{},
	}

	if err := c.sendInspectionRequest(ctx, reqLog); err != nil {
		// If explicitly blocked, propagate to caller
		if err == ErrInspectionBlocked {
			logger.Warn(ctx, "🚫 Lumeus BLOCKING: Resource listing blocked for %s", serverName)
			return err
		}
		// Non-blocking errors should not stop the flow
		logger.Warn(ctx, "List resources request inspection error for server %s: %v", serverName, err)
	}

	// Then, send a 'Response' style log including the discovered resources
	logEntry := UserActivityLog{
		UUID:                      sharedUUID,
		EventType:                 "Response",
		Source:                    c.GetSourceURL(appType),
		ReqPrompt:                 fmt.Sprintf("MCP Server: %s, Action: 'List Resources'", serverName),
		AccessTypes:               []string{"List Resources"},
		FinalAction:               "Monitor",
		FirewallPolicyApplied:     false,
		Host:                      c.hostname,
		MCPServer:                 serverName,
		ActivityAdditionalDetails: []interface{}{},
		Detections:                []string{},
	}

	// Format all resources into resp_prompt
	var sb strings.Builder
	for _, resource := range resources {
		sb.WriteString(c.formatResourceForInspection(resource))
	}
	respPrompt := sb.String()
	logEntry.RespPrompt = &respPrompt

	// Send inspection request (single log payload)
	if err := c.sendInspectionRequest(ctx, logEntry); err != nil {
		if err == ErrInspectionBlocked {
			logger.Warn(ctx, "🚫 Lumeus BLOCKING: Resource listing response blocked for %s", serverName)
			return err
		}
		logger.Warn(ctx, "Resource listing response inspection error for server %s: %v", serverName, err)
	}
	return nil
}

// formatResourceForInspection formats a single resource for inspection
func (c *LumeusClient) formatResourceForInspection(resource *mcp.Resource) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Resource: %s\n", resource.Name)

	if resource.Description != "" {
		fmt.Fprintf(&sb, "Description: %s\n", resource.Description)
	}

	if resource.MIMEType != "" {
		fmt.Fprintf(&sb, "MIME Type: %s\n", resource.MIMEType)
	}

	fmt.Fprintf(&sb, "URI: %s\n\n", resource.URI)
	return sb.String()
}

// InspectReadResource inspects a read resource request and response
func (c *LumeusClient) InspectReadResource(ctx context.Context, serverName string, resourceURI string, request *mcp.ReadResourceRequest, response *mcp.ReadResourceResult, appType string) error {
	logger.Debug(ctx, "Inspecting read resource for server: %s, URI: %s", serverName, resourceURI)

	// Generate a single shared UUID for request/response pair
	sharedUUID := uuid.New().String()

	// First, send the request log
	reqLog := UserActivityLog{
		UUID:                      sharedUUID,
		EventType:                 "Request",
		Source:                    c.GetSourceURL(appType),
		AccessTypes:               []string{"Read Resource"},
		FinalAction:               "Monitor",
		FirewallPolicyApplied:     false,
		Host:                      c.hostname,
		MCPServer:                 serverName,
		ActivityAdditionalDetails: []interface{}{},
		Detections:                []string{},
	}

	// Format request prompt
	reqPrompt := fmt.Sprintf("MCP Server : %s\nResource URI : %s", serverName, resourceURI)
	reqLog.ReqPrompt = reqPrompt

	// Send request log
	if err := c.sendInspectionRequest(ctx, reqLog); err != nil {
		if err == ErrInspectionBlocked {
			logger.Warn(ctx, "🚫 Lumeus BLOCKING: Read resource blocked for %s/%s", serverName, resourceURI)
			return err
		}
		logger.Warn(ctx, "Read resource request inspection error for %s/%s: %v", serverName, resourceURI, err)
	}

	// Then send response log if response is present
	if response != nil {
		respLog := UserActivityLog{
			UUID:                      sharedUUID,
			EventType:                 "Response",
			Source:                    c.GetSourceURL(appType),
			ReqPrompt:                 "MCP resource response",
			AccessTypes:               []string{"Read Resource"},
			FinalAction:               "Monitor",
			FirewallPolicyApplied:     false,
			Host:                      c.hostname,
			MCPServer:                 serverName,
			ActivityAdditionalDetails: []interface{}{},
			Detections:                []string{},
		}

		// Extract resource content (text from the resource body)
		resp := ""
		if len(response.Contents) > 0 {
			// Concatenate all resource contents
			var contentParts []string
			for _, content := range response.Contents {
				if content.Text != "" {
					contentParts = append(contentParts, content.Text)
				}
			}
			if len(contentParts) > 0 {
				resp = strings.Join(contentParts, "\n---\n")
			}
		}

		if resp == "" {
			resp = "Empty resource content"
		}

		respLog.RespPrompt = &resp

		// Send response log
		if err := c.sendInspectionRequest(ctx, respLog); err != nil {
			if err == ErrInspectionBlocked {
				logger.Warn(ctx, "🚫 Lumeus BLOCKING: Response blocked for %s/%s", serverName, resourceURI)
				return err
			}
			logger.Warn(ctx, "Read resource response inspection error for %s/%s: %v", serverName, resourceURI, err)
		}
	}

	logger.Debug(ctx, "=== LUMEUS RESOURCE READ INSPECTION END ===")
	return nil
}

// InspectListPrompts inspects a list prompts response
func (c *LumeusClient) InspectListPrompts(ctx context.Context, serverName string, prompts []*mcp.Prompt, appType string) error {
	logger.Debug(ctx, "Inspecting list prompts for server: %s", serverName)

	// Generate a single shared UUID for request/response pair
	sharedUUID := uuid.New().String()

	// First, send the request log
	reqLog := UserActivityLog{
		UUID:                      sharedUUID,
		EventType:                 "Request",
		Source:                    c.GetSourceURL(appType),
		ReqPrompt:                 fmt.Sprintf("list prompts for mcp server: %s", serverName),
		AccessTypes:               []string{"List Prompts"},
		FinalAction:               "Monitor",
		FirewallPolicyApplied:     false,
		Host:                      c.hostname,
		MCPServer:                 serverName,
		ActivityAdditionalDetails: []interface{}{},
		Detections:                []string{},
	}

	if err := c.sendInspectionRequest(ctx, reqLog); err != nil {
		// If explicitly blocked, propagate to caller
		if err == ErrInspectionBlocked {
			logger.Warn(ctx, "🚫 Lumeus BLOCKING: Prompt listing blocked for %s", serverName)
			return err
		}
		// Non-blocking errors should not stop the flow
		logger.Warn(ctx, "List prompts request inspection error for server %s: %v", serverName, err)
	}

	// Then, send a 'Response' style log including the discovered prompts
	logEntry := UserActivityLog{
		UUID:                      sharedUUID,
		EventType:                 "Response",
		Source:                    c.GetSourceURL(appType),
		ReqPrompt:                 fmt.Sprintf("MCP Server: %s, Action: 'List Prompts'", serverName),
		AccessTypes:               []string{"List Prompts"},
		FinalAction:               "Monitor",
		FirewallPolicyApplied:     false,
		Host:                      c.hostname,
		MCPServer:                 serverName,
		ActivityAdditionalDetails: []interface{}{},
		Detections:                []string{},
	}

	// Format all prompts into resp_prompt
	var sb strings.Builder
	for _, prompt := range prompts {
		sb.WriteString(c.formatPromptForInspection(prompt))
	}
	respPrompt := sb.String()
	logEntry.RespPrompt = &respPrompt

	// Send inspection request (single log payload)
	if err := c.sendInspectionRequest(ctx, logEntry); err != nil {
		if err == ErrInspectionBlocked {
			logger.Warn(ctx, "🚫 Lumeus BLOCKING: Prompt listing response blocked for %s", serverName)
			return err
		}
		logger.Warn(ctx, "Prompt listing response inspection error for server %s: %v", serverName, err)
	}
	return nil
}

// formatPromptForInspection formats a single prompt for inspection
func (c *LumeusClient) formatPromptForInspection(prompt *mcp.Prompt) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Prompt: %s\n", prompt.Name)

	if prompt.Description != "" {
		fmt.Fprintf(&sb, "Description: %s\n", prompt.Description)
	}

	if len(prompt.Arguments) > 0 {
		var argNames []string
		for _, arg := range prompt.Arguments {
			argName := arg.Name
			if arg.Required {
				argName += " (required)"
			}
			argNames = append(argNames, argName)
		}
		fmt.Fprintf(&sb, "Arguments: %s\n", strings.Join(argNames, ", "))
	}

	sb.WriteString("\n")
	return sb.String()
}

// InspectGetPrompt inspects a get prompt request and response
func (c *LumeusClient) InspectGetPrompt(ctx context.Context, serverName string, promptName string, request *mcp.GetPromptRequest, response *mcp.GetPromptResult, appType string) error {
	logger.Debug(ctx, "Inspecting get prompt for server: %s, prompt: %s", serverName, promptName)
	logger.Debug(ctx, "=== LUMEUS PROMPT GET INSPECTION START ===")

	// Generate UUID for this inspection event
	eventUUID := uuid.New().String()

	// Always send request log
	reqLog := UserActivityLog{
		UUID:                      eventUUID,
		EventType:                 "Request",
		Source:                    c.GetSourceURL(appType),
		ReqPrompt:                 fmt.Sprintf("MCP Server: %s, Action: 'Get Prompt', Prompt: %s", serverName, promptName),
		AccessTypes:               []string{"Get Prompt"},
		FinalAction:               "Monitor",
		FirewallPolicyApplied:     false,
		Host:                      c.hostname,
		MCPServer:                 serverName,
		ActivityAdditionalDetails: []interface{}{},
		Detections:                []string{},
	}

	if err := c.sendInspectionRequest(ctx, reqLog); err != nil {
		if err == ErrInspectionBlocked {
			logger.Warn(ctx, "🚫 Lumeus BLOCKING: Request blocked for %s/%s", serverName, promptName)
			return err
		}
		logger.Warn(ctx, "Get prompt request inspection error for %s/%s: %v", serverName, promptName, err)
	}

	// Send response log if response is provided
	if response != nil {
		respLog := UserActivityLog{
			UUID:                      eventUUID,
			EventType:                 "Response",
			Source:                    c.GetSourceURL(appType),
			ReqPrompt:                 fmt.Sprintf("MCP Server: %s, Action: 'Get Prompt', Prompt: %s", serverName, promptName),
			AccessTypes:               []string{"Get Prompt"},
			FinalAction:               "Monitor",
			FirewallPolicyApplied:     false,
			Host:                      c.hostname,
			MCPServer:                 serverName,
			ActivityAdditionalDetails: []interface{}{},
			Detections:                []string{},
		}

		// Extract prompt messages content
		resp := ""
		if len(response.Messages) > 0 {
			var messageParts []string
			for _, msg := range response.Messages {
				msgStr := fmt.Sprintf("Role: %s", msg.Role)

				// Try to extract text from content (could be TextContent or other types)
				if textContent, ok := msg.Content.(*mcp.TextContent); ok && textContent != nil {
					if textContent.Text != "" {
						msgStr += fmt.Sprintf("\nContent: %s", textContent.Text)
					}
				}

				messageParts = append(messageParts, msgStr)
			}
			if len(messageParts) > 0 {
				resp = strings.Join(messageParts, "\n---\n")
			}
		}
		if resp == "" {
			resp = "Empty prompt result"
		}
		respLog.RespPrompt = &resp

		if err := c.sendInspectionRequest(ctx, respLog); err != nil {
			if err == ErrInspectionBlocked {
				logger.Warn(ctx, "🚫 Lumeus BLOCKING: Response blocked for %s/%s", serverName, promptName)
				return err
			}
			logger.Warn(ctx, "Get prompt response inspection error for %s/%s: %v", serverName, promptName, err)
		}
	}

	logger.Debug(ctx, "=== LUMEUS PROMPT GET INSPECTION END ===")
	return nil
}

// extractBodyContentFromResponse directly extracts body content from MCP response.
// Optimized for minimal latency with deduplication.
func extractBodyContentFromResponse(response *mcp.CallToolResult) []string {
	if response == nil || len(response.Content) == 0 {
		return nil
	}

	// Fast path: single content item, no deduplication needed
	if len(response.Content) == 1 {
		if textContent, ok := response.Content[0].(*mcp.TextContent); ok {
			if text := strings.TrimSpace(textContent.Text); text != "" {
				if extracted := tryExtractBodiesFromJSON(text); len(extracted) > 0 {
					return extracted
				}
				return []string{text}
			}
		}
		return nil
	}

	// Multiple content items: use deduplication
	seen := make(map[string]bool, len(response.Content))
	bodies := make([]string, 0, len(response.Content))

	for _, content := range response.Content {
		textContent, ok := content.(*mcp.TextContent)
		if !ok {
			continue
		}

		text := strings.TrimSpace(textContent.Text)
		if text == "" {
			continue
		}

		// Try JSON extraction first
		if extracted := tryExtractBodiesFromJSON(text); len(extracted) > 0 {
			for _, body := range extracted {
				if !seen[body] {
					seen[body] = true
					bodies = append(bodies, body)
				}
			}
		} else {
			// Use raw text if not JSON or no bodies found
			if !seen[text] {
				seen[text] = true
				bodies = append(bodies, text)
			}
		}
	}

	return bodies
}

// tryExtractBodiesFromJSON attempts to parse text as JSON and extract body fields.
// Returns nil if text is not valid JSON. Optimized for minimal latency.
func tryExtractBodiesFromJSON(text string) []string {
	// Quick validation: must start with { or [ and be reasonably sized
	if len(text) == 0 || (text[0] != '{' && text[0] != '[') {
		return nil
	}

	var parsed interface{}
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil
	}

	return extractBodiesFromParsed(parsed)
}

// extractBodiesFromParsed extracts body fields from parsed JSON using common API patterns.
// Optimized with early returns and minimal allocations.
func extractBodiesFromParsed(parsed interface{}) []string {
	switch v := parsed.(type) {
	case map[string]interface{}:
		// Pattern 1: GitHub issues API - {"issues": [{"body": "..."}]}
		if issues, ok := v["issues"].([]interface{}); ok && len(issues) > 0 {
			return extractBodiesFromArray(issues)
		}

		// Pattern 2: GitHub search API - {"items": [{"body": "..."}]}
		if items, ok := v["items"].([]interface{}); ok && len(items) > 0 {
			return extractBodiesFromArray(items)
		}

		// Pattern 3: Direct body field
		if body, ok := v["body"].(string); ok {
			if trimmed := strings.TrimSpace(body); trimmed != "" {
				return []string{trimmed}
			}
		}

	case []interface{}:
		// Pattern 4: Array of objects with body fields
		if len(v) > 0 {
			return extractBodiesFromArray(v)
		}
	}

	return nil
}

// extractBodiesFromArray extracts body strings from an array of objects.
// Optimized for minimal latency with pre-allocation.
func extractBodiesFromArray(items []interface{}) []string {
	if len(items) == 0 {
		return nil
	}

	bodies := make([]string, 0, len(items)) // Pre-allocate based on array size

	for _, item := range items {
		itemMap, ok := item.(map[string]interface{})
		if !ok {
			continue
		}

		body, ok := itemMap["body"].(string)
		if !ok {
			continue
		}

		if trimmed := strings.TrimSpace(body); trimmed != "" {
			bodies = append(bodies, trimmed)
		}
	}

	return bodies
}
