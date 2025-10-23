package inspection

import (
	"context"
	"os"

	"github.com/okulis/cosmic-mcp-gateway/pkg/logger"
)

// NewClient creates an inspection client based on configuration
func NewClient(config Config) (Client, error) {
	registry := NewRegistry()
	registerBuiltinClients(registry)
	return registry.Create(config)
}

// NewClientFromEnv creates an inspection client from environment variables
// Deprecated: Use NewClientWithPort instead
func NewClientFromEnv() Client {
	port := os.Getenv("LUMEUS_CALLBACK_PORT")
	return NewClientWithPort(context.Background(), port)
}

// NewClientWithPort creates an inspection client with the specified callback port
// If port is empty, a no-op client is returned
func NewClientWithPort(ctx context.Context, port string) Client {
	logger.Debug(ctx, "=== INSPECTION CLIENT FACTORY ===")
	logger.Debug(ctx, "Creating inspection client with callback port: '%s'", port)

	// Check if Lumeus inspection is enabled
	if port != "" {
		logger.Info(ctx, "Creating Lumeus inspection client with port: %s", port)

		config := Config{
			Enabled: true,
			Type:    "lumeus",
			Settings: map[string]interface{}{
				"port": port,
			},
		}

		client, err := NewClient(config)
		if err != nil {
			logger.Error(ctx, "Failed to create Lumeus client, falling back to no-op: %v", err)
			// Fall back to no-op client on error
			return &NoOpClient{}
		}

		logger.Info(ctx, "Successfully created Lumeus inspection client")
		return client
	}

	logger.Info(ctx, "No inspection configuration found, using no-op client")
	// Return no-op client if no inspection is configured
	return &NoOpClient{}
}

// registerBuiltinClients registers all built-in inspection clients
func registerBuiltinClients(registry *Registry) {
	// Register Lumeus client factory
	registry.Register("lumeus", func(config Config) (Client, error) {
		return NewLumeusClient(config)
	})

	// Add future client types here
	// registry.Register("other_provider", func(config Config) (Client, error) {
	//     return NewOtherClient(config)
	// })
}
