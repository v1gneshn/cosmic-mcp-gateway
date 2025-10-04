# Inspection Package

The inspection package provides a flexible framework for inspecting and auditing MCP operations in the gateway.

## Architecture

### Interface-Based Design

The package uses an interface-based architecture that allows for multiple inspection client implementations:

```go
type Client interface {
    InspectListTools(ctx context.Context, serverName string, tools []*mcp.Tool) error
    InspectCallTool(ctx context.Context, serverName string, toolName string, request *mcp.CallToolRequest, response *mcp.CallToolResult) error
    IsEnabled() bool
    GetName() string
}
```

### Built-in Clients

#### LumeusClient
- **Purpose**: Integrates with Lumeus backend inspection endpoint
- **Configuration**: Uses `LUMEUS_CALLBACK_PORT` environment variable
- **Endpoint**: `http://localhost:{port}/post_mcp_log`
- **Features**:
  - Sends UserActivityLog format
  - Handles 403 responses (blocks operations)
  - Supports both List Tools and Call Tool inspection

#### NoOpClient
- **Purpose**: No-operation client when inspection is disabled
- **Use case**: Default fallback when no inspection is configured

## Usage

### Basic Usage

```go
// Create client from environment
client := inspection.NewClientFromEnv()

// Check if enabled
if client.IsEnabled() {
    // Inspect list tools
    err := client.InspectListTools(ctx, "git", tools)
    if err == inspection.ErrInspectionBlocked {
        // Handle blocked operation
    }
}
```

### Configuration-Based Usage

```go
config := inspection.Config{
    Enabled: true,
    Type:    "lumeus",
    Settings: map[string]interface{}{
        "port": "8080",
        "base_url": "http://localhost:8080",
    },
}

client, err := inspection.NewClient(config)
if err != nil {
    // Handle error
}
```

## Adding New Inspection Clients

### 1. Implement the Client Interface

```go
type MyClient struct {
    name    string
    enabled bool
    config  map[string]interface{}
}

func (c *MyClient) InspectListTools(ctx context.Context, serverName string, tools []*mcp.Tool) error {
    // Your inspection logic here
    return nil
}

func (c *MyClient) InspectCallTool(ctx context.Context, serverName string, toolName string, request *mcp.CallToolRequest, response *mcp.CallToolResult) error {
    // Your inspection logic here
    return nil
}

func (c *MyClient) IsEnabled() bool {
    return c.enabled
}

func (c *MyClient) GetName() string {
    return c.name
}
```

### 2. Create a Factory Function

```go
func NewMyClient(config Config) (*MyClient, error) {
    return &MyClient{
        name:    "myclient",
        enabled: true,
        config:  config.Settings,
    }, nil
}
```

### 3. Register the Client

Add to `factory.go`:

```go
func registerBuiltinClients(registry *Registry) {
    registry.Register("lumeus", func(config Config) (Client, error) {
        return NewLumeusClient(config)
    })
    
    // Add your client here
    registry.Register("myclient", func(config Config) (Client, error) {
        return NewMyClient(config)
    })
}
```

### 4. Use the New Client

```go
config := inspection.Config{
    Enabled: true,
    Type:    "myclient",
    Settings: map[string]interface{}{
        "custom_setting": "value",
    },
}

client, err := inspection.NewClient(config)
```

## Error Handling

The package defines a standard error for blocked operations:

```go
var ErrInspectionBlocked = errors.New("inspection blocked by security policy")
```

When an inspection client returns this error, the gateway will:
- Skip tool registration for List Tools operations
- Block tool execution for Call Tool operations

## Integration with Gateway

The gateway automatically uses the inspection system:

```go
// Gateway initialization
gateway := &MCPGateway{
    inspectionClient: inspection.NewClientFromEnv(),
}

// Tool registration with inspection
if gateway.inspectionClient.IsEnabled() {
    if err := gateway.inspectionClient.InspectListTools(ctx, serverName, tools); err != nil {
        if err == inspection.ErrInspectionBlocked {
            // Skip this server
            continue
        }
    }
}
```

## Examples

See `example_client.go` for a complete example of implementing a custom inspection client with validation logic.