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

//go:generate mockery --name=Client --output=../mocks --outpkg=mocks

// Client defines the interface for inspection clients
type Client interface {
	// InspectListTools inspects a list tools response
	InspectListTools(ctx context.Context, serverName string, tools []*mcp.Tool, appType string) error

	// InspectCallTool inspects a tool call request and response
	InspectCallTool(ctx context.Context, serverName string, toolName string, request *mcp.CallToolRequest, response *mcp.CallToolResult, appType string) error

	// InspectListResources inspects a list resources response
	InspectListResources(ctx context.Context, serverName string, resources []*mcp.Resource, appType string) error

	// InspectReadResource inspects a read resource request and response
	InspectReadResource(ctx context.Context, serverName string, resourceURI string, request *mcp.ReadResourceRequest, response *mcp.ReadResourceResult, appType string) error

	// InspectListPrompts inspects a list prompts response
	InspectListPrompts(ctx context.Context, serverName string, prompts []*mcp.Prompt, appType string) error

	// InspectGetPrompt inspects a get prompt request and response
	InspectGetPrompt(ctx context.Context, serverName string, promptName string, request *mcp.GetPromptRequest, response *mcp.GetPromptResult, appType string) error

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

// InspectListResources implements Client interface (no-op)
func (n *NoOpClient) InspectListResources(ctx context.Context, serverName string, resources []*mcp.Resource, appType string) error {
	logger.Debug(ctx, "NoOpClient: Skipping list resources inspection for server %s (%d resources)", serverName, len(resources))
	return nil
}

// InspectReadResource implements Client interface (no-op)
func (n *NoOpClient) InspectReadResource(ctx context.Context, serverName string, resourceURI string, request *mcp.ReadResourceRequest, response *mcp.ReadResourceResult, appType string) error {
	logger.Debug(ctx, "NoOpClient: Skipping read resource inspection for server %s, URI %s", serverName, resourceURI)
	return nil
}

// InspectListPrompts implements Client interface (no-op)
func (n *NoOpClient) InspectListPrompts(ctx context.Context, serverName string, prompts []*mcp.Prompt, appType string) error {
	logger.Debug(ctx, "NoOpClient: Skipping list prompts inspection for server %s (%d prompts)", serverName, len(prompts))
	return nil
}

// InspectGetPrompt implements Client interface (no-op)
func (n *NoOpClient) InspectGetPrompt(ctx context.Context, serverName string, promptName string, request *mcp.GetPromptRequest, response *mcp.GetPromptResult, appType string) error {
	logger.Debug(ctx, "NoOpClient: Skipping get prompt inspection for server %s, prompt %s", serverName, promptName)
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
