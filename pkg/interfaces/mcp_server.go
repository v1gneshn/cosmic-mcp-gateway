package interfaces

import (
	"context"

	"github.com/okulis/cosmic-mcp-gateway/pkg/types"
)

//go:generate mockery --name=MCPServer --output=../mocks --outpkg=mocks

// MCPServer represents the interface for MCP server operations
type MCPServer interface {
	// Name returns the server name
	Name() string
	
	// Initialize initializes the server connection
	Initialize(ctx context.Context) error
	
	// ListTools lists all available tools from the server
	ListTools(ctx context.Context) ([]types.Tool, error)
	
	// CallTool calls a specific tool with the given request
	CallTool(ctx context.Context, request types.CallToolRequest) (*types.CallToolResult, error)
	
	// Close closes the server connection
	Close() error
}