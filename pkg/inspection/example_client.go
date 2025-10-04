package inspection

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/okulis/cosmic-mcp-gateway/pkg/logger"
)

// ExampleClient demonstrates how to implement a custom inspection client
// This is a template for adding new inspection providers
type ExampleClient struct {
	name    string
	enabled bool
	config  map[string]interface{}
}

// NewExampleClient creates a new example inspection client
func NewExampleClient(config Config) (*ExampleClient, error) {
	enabled := true
	if enabledVal, ok := config.Settings["enabled"].(bool); ok {
		enabled = enabledVal
	}

	return &ExampleClient{
		name:    "example",
		enabled: enabled,
		config:  config.Settings,
	}, nil
}

// InspectListTools implements Client interface
func (c *ExampleClient) InspectListTools(ctx context.Context, serverName string, tools []*mcp.Tool) error {
	if !c.enabled {
		return nil
	}

	logger.Debug(ctx, "[%s] Inspecting %d tools from server: %s", c.name, len(tools), serverName)

	// Example inspection logic:
	// 1. Check for suspicious tool names
	// 2. Validate tool descriptions
	// 3. Apply custom business rules
	
	for _, tool := range tools {
		if err := c.validateTool(tool); err != nil {
			logger.Warn(ctx, "[%s] Tool validation failed for %s: %v", c.name, tool.Name, err)
			// You could return ErrInspectionBlocked here to block the tool
		}
	}

	return nil
}

// InspectCallTool implements Client interface
func (c *ExampleClient) InspectCallTool(ctx context.Context, serverName string, toolName string, request *mcp.CallToolRequest, response *mcp.CallToolResult) error {
	if !c.enabled {
		return nil
	}

	logger.Debug(ctx, "[%s] Inspecting tool call: %s/%s", c.name, serverName, toolName)

	// Example inspection logic:
	// 1. Validate request parameters
	// 2. Check response content
	// 3. Apply security policies
	
	if request != nil {
		if err := c.validateRequest(request); err != nil {
			logger.Warn(ctx, "[%s] Request validation failed: %v", c.name, err)
			return ErrInspectionBlocked
		}
	}

	if response != nil {
		if err := c.validateResponse(response); err != nil {
			logger.Warn(ctx, "[%s] Response validation failed: %v", c.name, err)
			return ErrInspectionBlocked
		}
	}

	return nil
}

// IsEnabled implements Client interface
func (c *ExampleClient) IsEnabled() bool {
	return c.enabled
}

// GetName implements Client interface
func (c *ExampleClient) GetName() string {
	return c.name
}

// validateTool validates a tool definition
func (c *ExampleClient) validateTool(tool *mcp.Tool) error {
	// Example validation rules
	if tool.Name == "" {
		return fmt.Errorf("tool name cannot be empty")
	}
	
	// Check for blacklisted tool names
	blacklist := []string{"dangerous_tool", "admin_only"}
	for _, blocked := range blacklist {
		if tool.Name == blocked {
			return fmt.Errorf("tool %s is blacklisted", tool.Name)
		}
	}
	
	return nil
}

// validateRequest validates a tool call request
func (c *ExampleClient) validateRequest(request *mcp.CallToolRequest) error {
	// Example validation rules
	if request.Params == nil {
		return fmt.Errorf("request params cannot be nil")
	}
	
	// Add custom validation logic here
	// e.g., check argument values, rate limiting, etc.
	
	return nil
}

// validateResponse validates a tool call response
func (c *ExampleClient) validateResponse(response *mcp.CallToolResult) error {
	// Example validation rules
	if response.IsError {
		// You might want to allow errors or apply special handling
		return nil
	}
	
	// Check response content
	for _, content := range response.Content {
		if err := c.validateContent(content); err != nil {
			return err
		}
	}
	
	return nil
}

// validateContent validates response content
func (c *ExampleClient) validateContent(content mcp.Content) error {
	// Example content validation
	switch c := content.(type) {
	case *mcp.TextContent:
		// Check for sensitive information in text
		if len(c.Text) > 10000 { // Example size limit
			return fmt.Errorf("response text too long")
		}
	case *mcp.ImageContent:
		// Validate image content if needed
		// Could check file size, format, etc.
	}
	
	return nil
}

// Factory function for registration
func newExampleClientFactory(config Config) (Client, error) {
	return NewExampleClient(config)
}

// To register this client, add to factory.go:
// registry.Register("example", newExampleClientFactory)