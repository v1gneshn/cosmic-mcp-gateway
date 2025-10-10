package inspection

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewClient_LumeusType(t *testing.T) {
	config := Config{
		Enabled: true,
		Type:    "lumeus",
		Settings: map[string]interface{}{
			"port": "8080",
		},
	}

	client, err := NewClient(config)

	// Assertions
	require.NoError(t, err)
	require.NotNil(t, client)
	assert.Equal(t, "lumeus", client.GetName())
}

func TestNewClient_UnknownType(t *testing.T) {
	config := Config{
		Enabled: true,
		Type:    "unknown-type",
		Settings: map[string]interface{}{
			"some_setting": "value",
		},
	}

	client, err := NewClient(config)

	// Assertions
	assert.Error(t, err)
	assert.Nil(t, client)
	assert.Contains(t, err.Error(), "unknown-type")
}

func TestNewClient_DisabledConfig(t *testing.T) {
	config := Config{
		Enabled: false,
		Type:    "lumeus",
		Settings: map[string]interface{}{
			"port": "8080",
		},
	}

	client, err := NewClient(config)

	// Assertions - should still create client based on type, enabled flag is checked at runtime
	require.NoError(t, err)
	require.NotNil(t, client)
}

func TestNewClientFromEnv_WithLumeusPort(t *testing.T) {
	// Set environment variable
	t.Setenv("LUMEUS_CALLBACK_PORT", "9090")

	client := NewClientFromEnv()

	// Assertions
	require.NotNil(t, client)
	assert.Equal(t, "lumeus", client.GetName())
	assert.True(t, client.IsEnabled())
}

func TestNewClientFromEnv_NoEnvironment(t *testing.T) {
	// Clear any existing LUMEUS_CALLBACK_PORT environment variable
	os.Unsetenv("LUMEUS_CALLBACK_PORT")

	client := NewClientFromEnv()

	// Assertions
	require.NotNil(t, client)
	assert.Equal(t, "noop", client.GetName())
	assert.False(t, client.IsEnabled())
}

func TestNewClientFromEnv_EmptyPort(t *testing.T) {
	// Set empty port value
	t.Setenv("LUMEUS_CALLBACK_PORT", "")

	client := NewClientFromEnv()

	// Assertions
	require.NotNil(t, client)
	assert.Equal(t, "noop", client.GetName())
	assert.False(t, client.IsEnabled())
}

func TestRegisterBuiltinClients(t *testing.T) {
	registry := NewRegistry()

	// Initially registry should be empty (or at least not have lumeus)
	config := Config{
		Enabled: true,
		Type:    "lumeus",
		Settings: map[string]interface{}{
			"port": "8080",
		},
	}

	// Before registration, should fail
	_, err := registry.Create(config)
	assert.Error(t, err)

	// Register built-in clients
	registerBuiltinClients(registry)

	// After registration, should succeed
	client, err := registry.Create(config)
	require.NoError(t, err)
	require.NotNil(t, client)
	assert.Equal(t, "lumeus", client.GetName())
}
