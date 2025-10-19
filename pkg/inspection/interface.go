package inspection

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/okulis/cosmic-mcp-gateway/pkg/logger"
)

// Common errors
var (
	ErrInspectionBlocked = errors.New("inspection blocked by security policy")
)

// Client defines the interface for inspection clients
type Client interface {
	// InspectListTools inspects a list tools response
	InspectListTools(ctx context.Context, serverName string, tools []*mcp.Tool, appType string) error

	// InspectCallTool inspects a tool call request and response
	InspectCallTool(ctx context.Context, serverName string, toolName string, request *mcp.CallToolRequest, response *mcp.CallToolResult, appType string) error

	// IsEnabled checks if inspection is enabled
	IsEnabled() bool

	// GetName returns the name of the inspection client
	GetName() string
}

// Config defines common configuration for inspection clients
type Config struct {
	Enabled  bool                   `json:"enabled"`
	Type     string                 `json:"type"` // "lumeus", "custom", etc.
	Settings map[string]interface{} `json:"settings"`
}

// Factory is a function that creates an inspection client
type Factory func(config Config) (Client, error)

// Registry holds registered inspection client factories
type Registry struct {
	factories map[string]Factory
}

// NewRegistry creates a new inspection client registry
func NewRegistry() *Registry {
	return &Registry{
		factories: make(map[string]Factory),
	}
}

// Register registers a new inspection client factory
func (r *Registry) Register(name string, factory Factory) {
	r.factories[name] = factory
}

// Create creates an inspection client based on configuration
func (r *Registry) Create(config Config) (Client, error) {
	if !config.Enabled {
		return &NoOpClient{}, nil
	}

	factory, exists := r.factories[config.Type]
	if !exists {
		return nil, errors.New("unknown inspection client type: " + config.Type)
	}

	return factory(config)
}

// NoOpClient is a no-operation client used when inspection is disabled
type NoOpClient struct{}

// InspectListTools implements Client interface (no-op)
func (n *NoOpClient) InspectListTools(ctx context.Context, serverName string, tools []*mcp.Tool, appType string) error {
	logger.Debug(ctx, "NoOpClient: Skipping list tools inspection for server %s (%d tools)", serverName, len(tools))
	return nil
}

// InspectCallTool implements Client interface (no-op)
func (n *NoOpClient) InspectCallTool(ctx context.Context, serverName string, toolName string, request *mcp.CallToolRequest, response *mcp.CallToolResult, appType string) error {
	logger.Debug(ctx, "NoOpClient: Skipping tool call inspection for server %s, tool %s", serverName, toolName)
	return nil
}

// IsEnabled implements Client interface
func (n *NoOpClient) IsEnabled() bool {
	return false
}

// GetName implements Client interface
func (n *NoOpClient) GetName() string {
	return "noop"
}
