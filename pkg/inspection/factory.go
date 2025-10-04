package inspection

import (
	"os"
)

// NewClient creates an inspection client based on configuration
func NewClient(config Config) (Client, error) {
	registry := NewRegistry()
	registerBuiltinClients(registry)
	return registry.Create(config)
}

// NewClientFromEnv creates an inspection client from environment variables
func NewClientFromEnv() Client {
	// Check if Lumeus inspection is enabled
	if os.Getenv("LUMEUS_CALLBACK_PORT") != "" {
		config := Config{
			Enabled: true,
			Type:    "lumeus",
			Settings: map[string]interface{}{
				"port": os.Getenv("LUMEUS_CALLBACK_PORT"),
			},
		}
		
		client, err := NewClient(config)
		if err != nil {
			// Fall back to no-op client on error
			return &NoOpClient{}
		}
		return client
	}
	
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