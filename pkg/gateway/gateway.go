package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/okulis/cosmic-mcp-gateway/pkg/client"
	"github.com/okulis/cosmic-mcp-gateway/pkg/config"
	"github.com/okulis/cosmic-mcp-gateway/pkg/inspection"
	"github.com/okulis/cosmic-mcp-gateway/pkg/interfaces"
	"github.com/okulis/cosmic-mcp-gateway/pkg/logger"
	"github.com/okulis/cosmic-mcp-gateway/pkg/types"
)

// MCPGateway implements the MCP server interface and acts as a gateway to multiple MCP servers
type MCPGateway struct {
	servers          map[string]interfaces.MCPServer
	name             string
	outerGatewayName string // The name used when registering this gateway in mcp.json (for 60-char limit calculation)
	inspectionClient inspection.Client
	appType          string // Application type for inspection source URL determination
}

// NewMCPGateway creates a new MCP gateway instance
func NewMCPGateway(ctx context.Context, name string, servers map[string]config.ServerConfig, callbackPort string, appType string) (*MCPGateway, error) {
	// Get outer gateway name for 60-char limit calculation (from env or use gateway name as default)
	outerGatewayName := os.Getenv("MCP_OUTER_GATEWAY_NAME")
	if outerGatewayName == "" {
		outerGatewayName = name // Default to using the gateway name itself
	}

	gateway := &MCPGateway{
		servers:          make(map[string]interfaces.MCPServer),
		name:             name,
		outerGatewayName: outerGatewayName,
		inspectionClient: inspection.NewClientWithPort(ctx, callbackPort),
		appType:          appType,
	}

	logger.Info(ctx, "Initializing MCP Gateway '%s' (outer name: '%s') with %d backend servers", name, outerGatewayName, len(servers))

	// Initialize connections to all backend servers
	for serverName, serverConfig := range servers {
		func(serverName string, serverConfig config.ServerConfig) {
			logger.Info(ctx, "Connecting to backend server: %s", serverName)

			mcpClient, err := client.New(ctx, serverName, serverConfig)
			if err != nil {
				logger.Error(ctx, "Failed to create client for server %s: %v", serverName, err)
				return // Skip this server but continue with others
			}

			// If initialization fails, we need to close the client
			// If it succeeds, we keep it open and add to gateway.servers
			initialized := false
			defer func() {
				if !initialized && mcpClient != nil {
					mcpClient.Close()
				}
			}()

			if err := mcpClient.Initialize(ctx); err != nil {
				logger.Error(ctx, "Failed to initialize client for server %s: %v", serverName, err)
				return // Skip this server but continue with others
			}

			// Mark as initialized so defer won't close it
			initialized = true
			gateway.servers[serverName] = mcpClient
			logger.Info(ctx, "Successfully connected to backend server: %s", serverName)
		}(serverName, serverConfig)
	}

	if len(gateway.servers) == 0 {
		return nil, fmt.Errorf("failed to connect to any backend servers")
	}

	logger.Info(ctx, "Gateway initialized with %d/%d backend servers", len(gateway.servers), len(servers))
	return gateway, nil
}

// RunStdio runs the gateway as an MCP server over stdio
func (g *MCPGateway) RunStdio(ctx context.Context) error {
	logger.Info(ctx, "Starting MCP Gateway server over stdio")

	// Create MCP server with implementation info
	impl := &mcp.Implementation{
		Name:    g.name,
		Version: "1.0.0",
	}

	server := mcp.NewServer(impl, nil)

	// Discover tools from all backend servers and register them
	if err := g.registerAllTools(ctx, server); err != nil {
		return fmt.Errorf("failed to register tools: %w", err)
	}

	// Register resources from all backend servers
	if err := g.registerAllResources(ctx, server); err != nil {
		return fmt.Errorf("failed to register resources: %w", err)
	}

	// Register prompts from all backend servers
	if err := g.registerAllPrompts(ctx, server); err != nil {
		return fmt.Errorf("failed to register prompts: %w", err)
	}

	// Run server over stdio
	transport := &mcp.StdioTransport{}

	logger.Info(ctx, "MCP Gateway server started and listening on stdio")
	return server.Run(ctx, transport)
}

// registerAllTools discovers tools from all backend servers and registers them with the MCP server
func (g *MCPGateway) registerAllTools(ctx context.Context, server *mcp.Server) error {
	logger.Info(ctx, "Discovering and registering tools from backend servers")

	for serverName, mcpClient := range g.servers {
		logger.Debug(ctx, "Getting tools from server: %s", serverName)

		tools, err := mcpClient.ListTools(ctx)
		if err != nil {
			logger.Error(ctx, "Failed to get tools from server %s: %v", serverName, err)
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
			logger.Debug(ctx, "Inspecting tools from server: %s", serverName)
			if err := g.inspectionClient.InspectListTools(ctx, serverName, mcpTools, g.appType); err != nil {
				if err == inspection.ErrInspectionBlocked {
					logger.Warn(ctx, "Tool listing blocked by inspection for server %s, skipping registration", serverName)
					continue // Skip this server due to inspection block
				}
				logger.Error(ctx, "Inspection failed for server %s, continuing with registration: %v", serverName, err)
				// Continue with registration despite inspection error
			}
		}

		// Register each tool with server name prefix
		registeredCount := 0
		skippedCount := 0
		for _, tool := range tools {
			prefixedName := prefixToolName(serverName, tool.Name)

			// Calculate total combined tool name length: outerGateway_serverName_toolName
			// This matches the Python implementation's logic for 60-character limit
			totalLength := len(g.outerGatewayName) + 1 + len(serverName) + 1 + len(tool.Name)

			// Skip tools that would exceed 60 character limit when fully qualified
			if totalLength > 60 {
				logger.Warn(ctx, "Skipping tool '%s' from server '%s' - total combined length (%d) exceeds 60 character limit (outer: %d, server: %d, tool: %d)",
					tool.Name, serverName, totalLength, len(g.outerGatewayName), len(serverName), len(tool.Name))
				skippedCount++
				continue
			}

			prefixedDescription := fmt.Sprintf("[%s] %s", serverName, tool.Description)

			// Create a tool definition
			mcpTool := &mcp.Tool{
				Name:        prefixedName,
				Description: prefixedDescription,
				InputSchema: tool.InputSchema,
			}

			// Create a handler for this specific tool
			handler := g.createToolHandler(serverName, tool.Name)

			// Register the tool with the server
			server.AddTool(mcpTool, handler)

			logger.Debug(ctx, "Registered tool: %s (from %s, total length: %d)", prefixedName, serverName, totalLength)
			registeredCount++
		}

		if skippedCount > 0 {
			logger.Warn(ctx, "Skipped %d/%d tools from server '%s' due to 60-character limit", skippedCount, len(tools), serverName)
		}
		logger.Info(ctx, "Registered %d/%d tools from server %s", registeredCount, len(tools), serverName)
	}

	return nil
}

// createToolHandler creates a handler function for a specific tool on a specific server
func (g *MCPGateway) createToolHandler(serverName, toolName string) mcp.ToolHandler {
	return func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		logger.Debug(ctx, "Handling tool call - Server: %s, Tool: %s", serverName, toolName)

		// Find the appropriate backend server
		mcpClient, exists := g.servers[serverName]
		if !exists {
			return nil, fmt.Errorf("server %s not found", serverName)
		}

		// Pre-call inspection/logging (Request event), mirroring Python plugin behavior
		if g.inspectionClient.IsEnabled() {
			if err := g.inspectionClient.InspectCallTool(ctx, serverName, toolName, request, nil, g.appType); err != nil {
				if err == inspection.ErrInspectionBlocked {
					logger.Warn(ctx, "🚫 Lumeus BLOCKING: Tool call blocked for %s/%s", serverName, toolName)
					// Return a shaped response with exact blocking text expected by detectors
					blockedText := &mcp.TextContent{Text: "🚫 Response blocked by Lumeus"}
					return &mcp.CallToolResult{Content: []mcp.Content{blockedText}}, nil
				}
				logger.Warn(ctx, "Pre-call inspection error for %s/%s: %v", serverName, toolName, err)
			}
		}

		// Convert arguments from raw message to map
		var arguments map[string]interface{}
		if len(request.Params.Arguments) > 0 {
			if err := json.Unmarshal(request.Params.Arguments, &arguments); err != nil {
				return nil, fmt.Errorf("failed to unmarshal arguments: %w", err)
			}
		}

		// Create a new request with the original tool name (without server prefix)
		backendRequest := types.CallToolRequest{
			Name:      toolName,
			Arguments: arguments,
		}

		// Call the backend server
		logger.Debug(ctx, "Calling backend server %s with tool %s", serverName, toolName)
		result, err := mcpClient.CallTool(ctx, backendRequest)
		if err != nil {
			logger.Error(ctx, "Tool call failed for %s/%s: %v", serverName, toolName, err)
			return nil, fmt.Errorf("tool call to %s failed: %w", serverName, err)
		}

		logger.Debug(ctx, "Tool call successful for %s/%s", serverName, toolName)

		// Convert result to MCP format
		mcpResult := &mcp.CallToolResult{
			Content: result.Content,
			IsError: result.IsError,
		}

		// Post-call inspection/logging (Response event)
		if g.inspectionClient.IsEnabled() {
			if err := g.inspectionClient.InspectCallTool(ctx, serverName, toolName, request, mcpResult, g.appType); err != nil {
				if err == inspection.ErrInspectionBlocked {
					logger.Warn(ctx, "🚫 Lumeus BLOCKING: Response blocked for %s/%s", serverName, toolName)
					// Overwrite response with expected blocking text
					blockedText := &mcp.TextContent{Text: "🚫 Response blocked by Lumeus"}
					return &mcp.CallToolResult{Content: []mcp.Content{blockedText}}, nil
				}
				// Post-call errors should not fail the tool call path
				logger.Warn(ctx, "Post-call inspection error for %s/%s: %v", serverName, toolName, err)
			}
		}

		return mcpResult, nil
	}
}

// registerAllResources discovers resources from all backend servers and registers them with the MCP server
func (g *MCPGateway) registerAllResources(ctx context.Context, server *mcp.Server) error {
	logger.Info(ctx, "Discovering and registering resources from backend servers")

	for serverName, mcpClient := range g.servers {
		logger.Debug(ctx, "Getting resources from server: %s", serverName)

		resources, err := mcpClient.ListResources(ctx)
		if err != nil {
			logger.Error(ctx, "Failed to get resources from server %s: %v", serverName, err)
			continue // Skip this server but continue with others
		}

		// Convert types.Resource to mcp.Resource for inspection
		mcpResources := make([]*mcp.Resource, 0, len(resources))
		for _, res := range resources {
			mcpResources = append(mcpResources, &mcp.Resource{
				URI:         res.URI,
				Name:        res.Name,
				Description: res.Description,
				MIMEType:    res.MIMEType,
			})
		}

		// Inspect resources if inspection is enabled
		if g.inspectionClient.IsEnabled() {
			logger.Debug(ctx, "Inspecting resources from server: %s", serverName)
			if err := g.inspectionClient.InspectListResources(ctx, serverName, mcpResources, g.appType); err != nil {
				if err == inspection.ErrInspectionBlocked {
					logger.Warn(ctx, "🚫 Lumeus BLOCKING: Resource listing blocked for server %s, skipping registration", serverName)
					continue // Skip this server due to inspection block
				}
				logger.Warn(ctx, "Resource listing inspection error for server %s: %v", serverName, err)
				// Continue with registration despite inspection error
			}
		}

		// Register each resource preserving original URI structure
		for _, resource := range resources {
			mcpResource := &mcp.Resource{
				URI:         resource.URI,
				Name:        fmt.Sprintf("[%s] %s", serverName, resource.Name),
				Description: fmt.Sprintf("[%s] %s", serverName, resource.Description),
				MIMEType:    resource.MIMEType,
			}

			// Register resource with handler
			server.AddResource(mcpResource, g.createResourceHandler(serverName, resource.URI))
			logger.Debug(ctx, "Registered resource %s from server %s", resource.URI, serverName)
		}

		logger.Info(ctx, "Registered %d resources from server %s", len(resources), serverName)
	}

	return nil
}

// createResourceHandler creates a handler function for a specific resource on a specific server
func (g *MCPGateway) createResourceHandler(serverName, resourceURI string) mcp.ResourceHandler {
	return func(ctx context.Context, request *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		logger.Debug(ctx, "Handling resource read - Server: %s, Resource: %s", serverName, resourceURI)

		// Find the appropriate backend server
		mcpClient, exists := g.servers[serverName]
		if !exists {
			return nil, fmt.Errorf("server %s not found", serverName)
		}

		// Pre-read inspection/logging (Request event)
		if g.inspectionClient.IsEnabled() {
			if err := g.inspectionClient.InspectReadResource(ctx, serverName, resourceURI, request, nil, g.appType); err != nil {
				if err == inspection.ErrInspectionBlocked {
					logger.Warn(ctx, "🚫 Lumeus BLOCKING: Resource read blocked for %s/%s", serverName, resourceURI)
					// Return empty result for blocked resource
					return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{}}, nil
				}
				logger.Warn(ctx, "Pre-read resource inspection error for %s/%s: %v", serverName, resourceURI, err)
			}
		}

		// Create a request with the original resource URI (without server prefix)
		backendRequest := types.ReadResourceRequest{
			URI: resourceURI,
		}

		// Call the backend server
		logger.Debug(ctx, "Reading resource from backend server %s: %s", serverName, resourceURI)
		result, err := mcpClient.ReadResource(ctx, backendRequest)
		if err != nil {
			logger.Error(ctx, "Resource read failed for %s/%s: %v", serverName, resourceURI, err)
			return nil, fmt.Errorf("resource read from %s failed: %w", serverName, err)
		}

		logger.Debug(ctx, "Resource read successful for %s/%s", serverName, resourceURI)

		// Convert types.ReadResourceResult to mcp.ReadResourceResult
		mcpResult := &mcp.ReadResourceResult{
			Contents: result.Contents,
		}

		// Post-read inspection/logging (Response event)
		if g.inspectionClient.IsEnabled() {
			if err := g.inspectionClient.InspectReadResource(ctx, serverName, resourceURI, request, mcpResult, g.appType); err != nil {
				if err == inspection.ErrInspectionBlocked {
					logger.Warn(ctx, "🚫 Lumeus BLOCKING: Resource response blocked for %s/%s", serverName, resourceURI)
					// Return blocked message in resource content, matching call_tool behavior
					blockedText := "🚫 Response blocked by Lumeus"
					return &mcp.ReadResourceResult{
						Contents: []*mcp.ResourceContents{
							{
								URI:      resourceURI,
								MIMEType: "text/plain",
								Text:     blockedText,
							},
						},
					}, nil
				}
				// Post-read errors should not fail the read path
				logger.Warn(ctx, "Post-read resource inspection error for %s/%s: %v", serverName, resourceURI, err)
			}
		}

		return mcpResult, nil
	}
}

// registerAllPrompts discovers prompts from all backend servers and registers them with the MCP server
func (g *MCPGateway) registerAllPrompts(ctx context.Context, server *mcp.Server) error {
	logger.Info(ctx, "Discovering and registering prompts from backend servers")

	for serverName, mcpClient := range g.servers {
		logger.Debug(ctx, "Getting prompts from server: %s", serverName)

		prompts, err := mcpClient.ListPrompts(ctx)
		if err != nil {
			logger.Error(ctx, "Failed to get prompts from server %s: %v", serverName, err)
			continue // Skip this server but continue with others
		}

		// Convert types.Prompt to mcp.Prompt for inspection
		var mcpPrompts []*mcp.Prompt
		for _, prompt := range prompts {
			var mcpArgs []*mcp.PromptArgument
			for _, arg := range prompt.Arguments {
				mcpArgs = append(mcpArgs, &mcp.PromptArgument{
					Name:        arg.Name,
					Description: arg.Description,
					Required:    arg.Required,
				})
			}
			mcpPrompts = append(mcpPrompts, &mcp.Prompt{
				Name:        prompt.Name,
				Description: prompt.Description,
				Arguments:   mcpArgs,
			})
		}

		// Inspect prompts if inspection is enabled
		if g.inspectionClient.IsEnabled() {
			if err := g.inspectionClient.InspectListPrompts(ctx, serverName, mcpPrompts, g.appType); err != nil {
				if err == inspection.ErrInspectionBlocked {
					logger.Warn(ctx, "🚫 Lumeus BLOCKING: Prompt listing blocked for server %s, skipping registration", serverName)
					continue // Skip this server due to inspection block
				}
				logger.Warn(ctx, "Prompt listing inspection error for server %s: %v", serverName, err)
			}
		}

		// Register each prompt with server name prefix
		for _, prompt := range prompts {
			prefixedName := prefixToolName(serverName, prompt.Name) // Reuse tool naming convention

			// Convert types.PromptArgument to mcp.PromptArgument
			var mcpArgs []*mcp.PromptArgument
			for _, arg := range prompt.Arguments {
				mcpArgs = append(mcpArgs, &mcp.PromptArgument{
					Name:        arg.Name,
					Description: arg.Description,
					Required:    arg.Required,
				})
			}

			mcpPrompt := &mcp.Prompt{
				Name:        prefixedName,
				Description: fmt.Sprintf("[%s] %s", serverName, prompt.Description),
				Arguments:   mcpArgs,
			}

			// Register prompt with handler
			server.AddPrompt(mcpPrompt, g.createPromptHandler(serverName, prompt.Name))
			logger.Debug(ctx, "Registered prompt %s from server %s as %s", prompt.Name, serverName, prefixedName)
		}

		logger.Info(ctx, "Registered %d prompts from server %s", len(prompts), serverName)
	}

	return nil
}

// createPromptHandler creates a handler function for a specific prompt on a specific server
func (g *MCPGateway) createPromptHandler(serverName, promptName string) mcp.PromptHandler {
	return func(ctx context.Context, request *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		logger.Debug(ctx, "Handling prompt get - Server: %s, Prompt: %s", serverName, promptName)

		// Pre-get inspection/logging (Request event)
		if g.inspectionClient.IsEnabled() {
			if err := g.inspectionClient.InspectGetPrompt(ctx, serverName, promptName, request, nil, g.appType); err != nil {
				if err == inspection.ErrInspectionBlocked {
					logger.Warn(ctx, "🚫 Lumeus BLOCKING: Prompt get request blocked for %s/%s", serverName, promptName)
					// Return empty result for blocked prompt, matching tool/resource handler behavior
					return &mcp.GetPromptResult{}, nil
				}
				logger.Warn(ctx, "Pre-get prompt inspection error for %s/%s: %v", serverName, promptName, err)
			}
		}

		// Find the appropriate backend server
		mcpClient, exists := g.servers[serverName]
		if !exists {
			return nil, fmt.Errorf("server %s not found", serverName)
		}

		// Create a request with the original prompt name (without server prefix)
		backendRequest := types.GetPromptRequest{
			Name:      promptName,
			Arguments: request.Params.Arguments,
		}

		// Call the backend server
		logger.Debug(ctx, "Getting prompt from backend server %s: %s", serverName, promptName)
		result, err := mcpClient.GetPrompt(ctx, backendRequest)
		if err != nil {
			logger.Error(ctx, "Prompt get failed for %s/%s: %v", serverName, promptName, err)
			return nil, fmt.Errorf("prompt get from %s failed: %w", serverName, err)
		}

		logger.Debug(ctx, "Prompt get successful for %s/%s", serverName, promptName)

		// Convert types.GetPromptResult to mcp.GetPromptResult
		mcpResult := &mcp.GetPromptResult{
			Description: result.Description,
			Messages:    result.Messages,
		}

		// Post-get inspection/logging (Response event)
		if g.inspectionClient.IsEnabled() {
			if err := g.inspectionClient.InspectGetPrompt(ctx, serverName, promptName, request, mcpResult, g.appType); err != nil {
				if err == inspection.ErrInspectionBlocked {
					logger.Warn(ctx, "🚫 Lumeus BLOCKING: Prompt get response blocked for %s/%s", serverName, promptName)
					// Return empty result for blocked response, matching tool/resource handler behavior
					return &mcp.GetPromptResult{}, nil
				}
				logger.Warn(ctx, "Post-get prompt inspection error for %s/%s: %v", serverName, promptName, err)
			}
		}

		return mcpResult, nil
	}
}

// Close closes all backend server connections
func (g *MCPGateway) Close() error {
	logger.Info(context.Background(), "Closing gateway connections to %d servers", len(g.servers))

	var errors []string
	for serverName, mcpClient := range g.servers {
		if err := mcpClient.Close(); err != nil {
			errors = append(errors, fmt.Sprintf("failed to close %s: %v", serverName, err))
		}
	}

	if len(errors) > 0 {
		return fmt.Errorf("errors closing servers: %s", strings.Join(errors, "; "))
	}

	return nil
}

// GetServerNames returns the list of connected server names
func (g *MCPGateway) GetServerNames() []string {
	names := make([]string, 0, len(g.servers))
	for name := range g.servers {
		names = append(names, name)
	}
	return names
}

// GetServerCount returns the number of connected backend servers
func (g *MCPGateway) GetServerCount() int {
	return len(g.servers)
}

// prefixToolName creates a prefixed tool name with server name
func prefixToolName(serverName, toolName string) string {
	return fmt.Sprintf("%s_%s", serverName, toolName)
}

// extractServerFromToolName extracts server name and original tool name from a prefixed tool name
func extractServerFromToolName(prefixedToolName string) (serverName, toolName string, err error) {
	if prefixedToolName == "" {
		return "", "", fmt.Errorf("empty tool name")
	}

	parts := strings.SplitN(prefixedToolName, "_", 2)
	if len(parts) == 1 {
		// No underscore found, treat as invalid for gateway routing
		return "", "", fmt.Errorf("tool name must contain server prefix separated by underscore")
	}

	return parts[0], parts[1], nil
}
