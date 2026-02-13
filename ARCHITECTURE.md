# Cosmic MCP Gateway - Architecture & Flow Documentation

## Table of Contents
1. [System Overview](#system-overview)
2. [Control Path: List Tools (Discovery Phase)](#control-path-list-tools)
3. [Data Path: Call Tool (Execution Phase)](#data-path-call-tool)
4. [Complete Code Trace](#complete-code-trace)
5. [Transport Types: Local vs Remote](#transport-types)

---

## System Overview

The cosmic-mcp-gateway acts as a **proxy/aggregator** that:
- Sits between MCP clients (like Cursor, Claude Desktop) and backend MCP servers
- Aggregates multiple MCP servers into a single gateway interface
- Provides security inspection/logging via Lumeus integration
- Supports three transport types: stdio, SSE, and HTTP

```
┌─────────────┐
│   Cursor    │
│  (Client)   │
└──────┬──────┘
       │ stdio
       ▼
┌─────────────────────┐
│  cosmic-mcp-gateway │◄──────┐
│    (Gateway/Proxy)   │       │ HTTP POST logs
└──────┬──────────────┘       │
       │ stdio/SSE/HTTP        │
       ▼                       │
┌─────────────┐         ┌─────┴────────┐
│  Backend    │         │    Lumeus    │
│ MCP Servers │         │   Inspection │
│ (git, JIRA) │         │    Service   │
└─────────────┘         └──────────────┘
```

---

## Control Path: List Tools (Discovery Phase)

### When Does It Trigger?

**STARTUP ONLY** - List Tools is triggered ONCE during gateway initialization, NOT during runtime.

### Flow Sequence

```
1. Application Start
   ↓
2. Gateway Initialization
   ↓
3. Backend Server Discovery
   ↓
4. Tool Registration
   ↓
5. Gateway Ready (listens on stdio)
```

### Complete Code Trace

#### Phase 1: Application Entry Point
**File:** `cmd/mcp-gateway/main.go`

```go
// Lines 24-122: main()
func main() {
    // Parse flags, initialize logger
    // ...
    
    // Determine mode: Gateway vs Client
    if *mcpJsonPath != "" || len(os.Args) > 1 && !*listOnly {
        // LINE 111: Enter Gateway Mode
        runGatewayMode(ctx, cfg, *gatewayName, resolvedCallbackPort, *appType)
    } else {
        // Client mode - for testing only
        runClientMode(ctx, cfg, *appType)
    }
}

// Lines 124-148: runGatewayMode()
func runGatewayMode(ctx context.Context, cfg *config.MCPConfig, gatewayName string, callbackPort string, appType string) error {
    // LINE 129: Extract servers from config
    servers, err := config.GetGatewayServers(cfg, gatewayName)
    
    // LINE 137: Create gateway instance
    gateway, err := gateway.NewMCPGateway(ctx, gatewayName, servers, callbackPort, appType)
    
    // LINE 147: Run gateway over stdio
    return gateway.RunStdio(ctx)
}
```

#### Phase 2: Gateway Initialization
**File:** `pkg/gateway/gateway.go`

```go
// Lines 29-84: NewMCPGateway()
func NewMCPGateway(ctx context.Context, name string, servers map[string]config.ServerConfig, callbackPort string, appType string) (*MCPGateway, error) {
    gateway := &MCPGateway{
        servers:          make(map[string]interfaces.MCPServer),
        name:             name,
        outerGatewayName: outerGatewayName,
        inspectionClient: inspection.NewClientWithPort(ctx, callbackPort),
        appType:          appType,
    }
    
    // LINE 47-76: For each backend server in config
    for serverName, serverConfig := range servers {
        // Create MCP client for this server
        mcpClient, err := client.New(ctx, serverName, serverConfig)
        
        // Initialize the client (establishes connection)
        if err := mcpClient.Initialize(ctx); err != nil {
            logger.Error(ctx, "Failed to initialize client for server %s: %v", serverName, err)
            return
        }
        
        // Store in gateway.servers map
        gateway.servers[serverName] = mcpClient
    }
    
    return gateway, nil
}
```

#### Phase 3: Client Connection to Backend
**File:** `pkg/client/client.go`

```go
// Lines 224-277: New()
func New(ctx context.Context, name string, cfg config.ServerConfig) (*MCPClient, error) {
    // Create transport based on config
    switch cfg.Transport {
    case config.TransportStdio:
        transport, err = mcpClient.createStdioTransport(ctx)
    case config.TransportSSE:
        transport, err = mcpClient.createSSETransport(ctx)
    case config.TransportHTTP:
        transport, err = mcpClient.createStreamableHTTPTransport(ctx)
    }
    
    // LINE 267: Connect to backend server
    session, err := mcpClient.client.Connect(ctx, transport, &mcp.ClientSessionOptions{})
    
    mcpClient.session = session
    return mcpClient, nil
}

// Lines 279-294: createStdioTransport()
func (c *MCPClient) createStdioTransport(ctx context.Context) (mcp.Transport, error) {
    // Spawn the backend process (e.g., "docker run -i --rm ghcr.io/github/github-mcp-server")
    cmd := exec.CommandContext(ctx, c.config.Command, c.config.Args...)
    
    // Set environment variables
    cmd.Env = os.Environ()
    for key, value := range c.config.Env {
        cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", key, value))
    }
    
    transport := &mcp.CommandTransport{Command: cmd}
    return transport, nil
}
```

#### Phase 4: Tool Discovery & Registration
**File:** `pkg/gateway/gateway.go`

```go
// Lines 86-118: RunStdio()
func (g *MCPGateway) RunStdio(ctx context.Context) error {
    server := mcp.NewServer(impl, nil)
    
    // LINE 99: Register all tools from backend servers
    if err := g.registerAllTools(ctx, server); err != nil {
        return fmt.Errorf("failed to register tools: %w", err)
    }
    
    // Also register resources and prompts...
    
    // LINE 117: Start listening on stdio (blocks here)
    return server.Run(ctx, transport)
}

// Lines 120-201: registerAllTools()
func (g *MCPGateway) registerAllTools(ctx context.Context, server *mcp.Server) error {
    // For each backend server
    for serverName, mcpClient := range g.servers {
        // LINE 127: **THIS IS WHERE LIST TOOLS HAPPENS**
        tools, err := mcpClient.ListTools(ctx)
        
        // Convert to mcp.Tool format
        var mcpTools []*mcp.Tool
        for _, tool := range tools {
            mcpTool := &mcp.Tool{
                Name:        tool.Name,
                Description: tool.Description,
                InputSchema: tool.InputSchema,
            }
            mcpTools = append(mcpTools, mcpTool)
        }
        
        // LINE 145-154: Send to Lumeus for inspection
        if g.inspectionClient.IsEnabled() {
            if err := g.inspectionClient.InspectListTools(ctx, serverName, mcpTools, g.appType); err != nil {
                if err == inspection.ErrInspectionBlocked {
                    // Skip this server's tools
                    continue
                }
            }
        }
        
        // LINE 158-192: Register each tool with server name prefix
        for _, tool := range tools {
            prefixedName := fmt.Sprintf("%s_%s", serverName, tool.Name)
            
            // Check 60-character limit
            if totalLength > 60 {
                skippedCount++
                continue
            }
            
            // Create handler for this tool
            handler := g.createToolHandler(serverName, tool.Name)
            
            // Register with MCP server
            server.AddTool(mcpTool, handler)
        }
    }
}
```

#### Phase 5: Backend Server List Tools Call
**File:** `pkg/client/client.go`

```go
// Lines 396-431: ListTools()
func (c *MCPClient) ListTools(ctx context.Context) ([]types.Tool, error) {
    // LINE 400: Call backend server's list tools endpoint
    response, err := c.session.ListTools(ctx, &mcp.ListToolsParams{})
    
    // Convert from SDK types to our types
    var tools []types.Tool
    for _, tool := range response.Tools {
        convertedTool := types.Tool{
            Name:        tool.Name,
            Description: tool.Description,
        }
        
        // Handle input schema
        if tool.InputSchema != nil {
            if schemaData, err := json.Marshal(tool.InputSchema); err == nil {
                convertedTool.InputSchema = schemaData
            }
        }
        
        tools = append(tools, convertedTool)
    }
    
    return tools, nil
}
```

#### Phase 6: Lumeus Inspection Logging
**File:** `pkg/inspection/lumeus.go`

```go
// Lines 189-252: InspectListTools()
func (c *LumeusClient) InspectListTools(ctx context.Context, serverName string, tools []*mcp.Tool, appType string) error {
    // Generate shared UUID for request/response pair
    sharedUUID := uuid.New().String()
    
    // LINE 196-209: Send REQUEST event
    reqLog := UserActivityLog{
        UUID:                  sharedUUID,
        EventType:             "Request",
        Source:                c.GetSourceURL(appType),
        ReqPrompt:             fmt.Sprintf("list tools for mcp server: %s", serverName),
        AccessTypes:           []string{"List Tools"},  // ← Changed from "List Tool"
        FinalAction:           "Monitor",
        Host:                  c.hostname,
        MCPServer:             serverName,
    }
    
    if err := c.sendInspectionRequest(ctx, reqLog); err != nil {
        if err == ErrInspectionBlocked {
            return err  // Propagate blocking error
        }
    }
    
    // LINE 221-250: Send RESPONSE event with tool details
    var toolDetails []string
    for _, tool := range tools {
        toolDetails = append(toolDetails, c.formatToolForInspection(tool))
    }
    respPrompt := strings.Join(toolDetails, "")
    
    logEntry := UserActivityLog{
        UUID:                  sharedUUID,  // Same UUID for stitching
        EventType:             "Response",
        Source:                c.GetSourceURL(appType),
        ReqPrompt:             fmt.Sprintf("MCP Server: %s, Action: 'List Tools'", serverName),
        RespPrompt:            &respPrompt,
        AccessTypes:           []string{"List Tools"},  // ← Changed from "List Tool"
        FinalAction:           "Monitor",
        Host:                  c.hostname,
        MCPServer:             serverName,
    }
    
    if err := c.sendInspectionRequest(ctx, logEntry); err != nil {
        if err == ErrInspectionBlocked {
            return err
        }
    }
    
    return nil
}

// Lines 296-344: sendInspectionRequest()
func (c *LumeusClient) sendInspectionRequest(ctx context.Context, log UserActivityLog) error {
    requestBody, err := json.Marshal(log)
    
    // LINE 310: POST to Lumeus callback endpoint
    url := fmt.Sprintf("%s/post_mcp_log", c.baseURL)
    httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(requestBody))
    
    httpReq.Header.Set("Content-Type", "application/json")
    
    resp, err := c.httpClient.Do(httpReq)
    
    // Handle response
    switch resp.StatusCode {
    case http.StatusOK:
        return nil
    case http.StatusForbidden:
        return ErrInspectionBlocked  // Will skip tool registration
    case http.StatusInternalServerError:
        return nil  // Continue despite error
    }
}
```

### Summary of List Tools Flow

1. **Startup Trigger:** Gateway starts → `main.go:111`
2. **Gateway Init:** Creates gateway instance → `gateway.go:137`
3. **Backend Connect:** Connects to each backend server → `client.go:267`
4. **Tool Discovery:** Calls `ListTools()` on each backend → `client.go:400`
5. **Inspection:** Sends Request + Response logs to Lumeus → `lumeus.go:211, 244`
6. **Registration:** Registers tools with gateway server → `gateway.go:188`
7. **Ready:** Gateway listens on stdio → `gateway.go:117`

**KEY POINT:** List Tools happens ONCE at startup, NOT per-request.

---

## Data Path: Call Tool (Execution Phase)

### When Does It Trigger?

**RUNTIME** - Every time a user/AI requests to use a tool during conversation.

### Flow Sequence

```
User/AI Request
   ↓
Cursor sends CallTool request
   ↓
Gateway receives on stdio
   ↓
Pre-call inspection (Request log)
   ↓
Route to backend server
   ↓
Backend executes tool
   ↓
Backend returns result
   ↓
Post-call inspection (Response log)
   ↓
Gateway returns to Cursor
```

### Complete Code Trace

#### Phase 1: Runtime Request Arrival
**File:** `pkg/gateway/gateway.go`

```go
// Lines 203-273: createToolHandler()
// This handler was registered during startup, now gets invoked
func (g *MCPGateway) createToolHandler(serverName, toolName string) mcp.ToolHandler {
    return func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
        logger.Debug(ctx, "Handling tool call - Server: %s, Tool: %s", serverName, toolName)
        
        // Find backend server
        mcpClient, exists := g.servers[serverName]
        if !exists {
            return nil, fmt.Errorf("server %s not found", serverName)
        }
        
        // LINE 215-225: **PRE-CALL INSPECTION** (Request event)
        if g.inspectionClient.IsEnabled() {
            if err := g.inspectionClient.InspectCallTool(ctx, serverName, toolName, request, nil, g.appType); err != nil {
                if err == inspection.ErrInspectionBlocked {
                    logger.Warn(ctx, "🚫 Lumeus BLOCKING: Tool call blocked")
                    blockedText := &mcp.TextContent{Text: "🚫 Response blocked by Lumeus"}
                    return &mcp.CallToolResult{Content: []mcp.Content{blockedText}}, nil
                }
            }
        }
        
        // LINE 228-239: Convert request arguments
        var arguments map[string]interface{}
        if len(request.Params.Arguments) > 0 {
            json.Unmarshal(request.Params.Arguments, &arguments)
        }
        
        backendRequest := types.CallToolRequest{
            Name:      toolName,
            Arguments: arguments,
        }
        
        // LINE 242-247: **CALL BACKEND SERVER**
        result, err := mcpClient.CallTool(ctx, backendRequest)
        if err != nil {
            return nil, fmt.Errorf("tool call to %s failed: %w", serverName, err)
        }
        
        // Convert to MCP format
        mcpResult := &mcp.CallToolResult{
            Content: result.Content,
            IsError: result.IsError,
        }
        
        // LINE 258-269: **POST-CALL INSPECTION** (Response event)
        if g.inspectionClient.IsEnabled() {
            if err := g.inspectionClient.InspectCallTool(ctx, serverName, toolName, request, mcpResult, g.appType); err != nil {
                if err == inspection.ErrInspectionBlocked {
                    logger.Warn(ctx, "🚫 Lumeus BLOCKING: Response blocked")
                    blockedText := &mcp.TextContent{Text: "🚫 Response blocked by Lumeus"}
                    return &mcp.CallToolResult{Content: []mcp.Content{blockedText}}, nil
                }
            }
        }
        
        return mcpResult, nil
    }
}
```

#### Phase 2: Backend Tool Execution
**File:** `pkg/client/client.go`

```go
// Lines 433-455: CallTool()
func (c *MCPClient) CallTool(ctx context.Context, request types.CallToolRequest) (*types.CallToolResult, error) {
    var result *types.CallToolResult
    
    // LINE 437: Wrap in retry logic for resilience
    err := c.withRetry(ctx, "tool call", request.Name, func() error {
        // LINE 438-443: **ACTUAL BACKEND CALL**
        response, err := c.session.CallTool(ctx, &mcp.CallToolParams{
            Name:      request.Name,
            Arguments: request.Arguments,
        })
        if err != nil {
            return fmt.Errorf("failed to call tool %s: %w", request.Name, err)
        }
        
        // Convert response
        result = &types.CallToolResult{
            Content: response.Content,
            IsError: response.IsError,
        }
        return nil
    })
    
    return result, err
}

// Lines 157-222: withRetry()
// Provides automatic retry with exponential backoff for connection errors
func (c *MCPClient) withRetry(ctx context.Context, operationName string, resourceIdentifier string, operation func() error) error {
    // Ensure connection is healthy
    if err := c.ensureConnected(ctx); err != nil {
        logger.Warn(ctx, "Failed to ensure connection")
    }
    
    maxRetries := *c.config.MaxRetries
    
    for attempt := 0; attempt <= maxRetries; attempt++ {
        if attempt > 0 {
            // Reconnect for SSE/HTTP
            if c.config.Transport == config.TransportSSE || c.config.Transport == config.TransportHTTP {
                if reconnectErr := c.reconnect(ctx); reconnectErr != nil {
                    logger.Warn(ctx, "Reconnection attempt failed")
                }
            }
            
            // Exponential backoff with jitter
            backoff := time.Duration(1<<uint(attempt-1)) * time.Second
            time.Sleep(backoff)
        }
        
        // Update last used time
        c.lastUsedTime = time.Now()
        
        err := operation()
        if err == nil {
            return nil  // Success
        }
        
        // Retry only for connection errors
        if isConnectionError(err) {
            continue
        }
        
        return err  // Non-connection error, fail immediately
    }
    
    return fmt.Errorf("failed after %d retries", maxRetries)
}
```

#### Phase 3: Lumeus Inspection for Tool Calls
**File:** `pkg/inspection/lumeus.go`

```go
// Lines 356-500: InspectCallTool()
func (c *LumeusClient) InspectCallTool(ctx context.Context, serverName string, toolName string, request *mcp.CallToolRequest, response *mcp.CallToolResult, appType string) error {
    key := cacheKey(serverName, toolName)
    
    // **TWO PHASES: Request (response == nil) and Response (response != nil)**
    
    if response == nil {
        // ============ REQUEST PHASE ============
        sharedUUID := uuid.New().String()
        
        // LINE 369-392: Format request prompt
        reqPrompt := fmt.Sprintf("MCP Server : %s\nResource name : %s", serverName, toolName)
        
        if request != nil && len(request.Params.Arguments) > 0 {
            var args map[string]interface{}
            json.Unmarshal(request.Params.Arguments, &args)
            reqPrompt += "\nParameters:"
            for paramName, paramValue := range args {
                reqPrompt += fmt.Sprintf("\n\t%s: %s", paramName, paramValue)
            }
        } else {
            reqPrompt += "\nParameters:\n\tNone"
        }
        
        // LINE 394-406: Create request log
        reqLog := UserActivityLog{
            UUID:        sharedUUID,
            EventType:   "Request",
            Source:      c.GetSourceURL(appType),
            AccessTypes: []string{"Call Tool"},
            FinalAction: "Monitor",
            Host:        c.hostname,
            MCPServer:   serverName,
            ReqPrompt:   reqPrompt,
        }
        
        // LINE 409-415: Send to Lumeus
        if err := c.sendInspectionRequest(ctx, reqLog); err != nil {
            if err == ErrInspectionBlocked {
                return err  // Block tool execution
            }
        }
        
        // LINE 419-426: Cache for response phase (O(1) lookup)
        cacheMutex.Lock()
        mcpEventCache[key] = &CacheEntry{
            UUID:      sharedUUID,
            Log:       &reqLog,
            Timestamp: time.Now(),
        }
        cacheMutex.Unlock()
        
        return nil
    }
    
    // ============ RESPONSE PHASE ============
    // LINE 432-434: Retrieve cached request
    cacheMutex.RLock()
    cachedEntry, exists := mcpEventCache[key]
    cacheMutex.RUnlock()
    
    if exists && cachedEntry != nil {
        // Verify cache entry is recent (within 30 seconds)
        if time.Since(cachedEntry.Timestamp) > cacheMatchWindow {
            logger.Warn(ctx, "Cached request is stale, sending as standalone")
            exists = false
        }
    }
    
    var respUUID string
    if exists {
        // LINE 455: Use cached UUID for stitching
        respUUID = cachedEntry.UUID
        
        // Clean up cache entry
        cacheMutex.Lock()
        delete(mcpEventCache, key)
        cacheMutex.Unlock()
    } else {
        // No cached request, use new UUID
        respUUID = uuid.New().String()
    }
    
    // LINE 465-489: Format response content
    var respContent string
    if response.IsError {
        respContent = fmt.Sprintf("Error: %v", response.Content)
    } else {
        for _, content := range response.Content {
            switch c := content.(type) {
            case *mcp.TextContent:
                respContent += c.Text
            case *mcp.ImageContent:
                respContent += fmt.Sprintf("[Image: %s]", c.MIMEType)
            case *mcp.ResourceContent:
                respContent += fmt.Sprintf("[Resource: %s]", c.Resource.URI)
            }
        }
    }
    
    // LINE 491-503: Create response log
    respLog := UserActivityLog{
        UUID:        respUUID,  // Same as request for stitching
        EventType:   "Response",
        Source:      c.GetSourceURL(appType),
        AccessTypes: []string{"Call Tool"},
        FinalAction: "Monitor",
        Host:        c.hostname,
        MCPServer:   serverName,
        ReqPrompt:   fmt.Sprintf("MCP Server : %s\nResource name : %s", serverName, toolName),
        RespPrompt:  &respContent,
    }
    
    // LINE 506-512: Send to Lumeus
    if err := c.sendInspectionRequest(ctx, respLog); err != nil {
        if err == ErrInspectionBlocked {
            return err  // Block response
        }
    }
    
    return nil
}
```

### Summary of Call Tool Flow

1. **Runtime Trigger:** User requests tool → Cursor sends CallTool over stdio
2. **Handler Invocation:** Gateway routes to handler → `gateway.go:205`
3. **Pre-call Inspection:** Sends Request log to Lumeus → `lumeus.go:409`
4. **Backend Execution:** Calls backend server → `client.go:438`
5. **Retry Logic:** Automatic retry with backoff if needed → `client.go:168`
6. **Post-call Inspection:** Sends Response log to Lumeus → `lumeus.go:506`
7. **Return Result:** Gateway returns to Cursor → `gateway.go:271`

**KEY POINT:** Call Tool happens EVERY TIME a tool is used during runtime.

---

## Complete Code Trace Summary

### File Dependency Map

```
main.go (Entry)
   ↓
   ├── gateway.go (Gateway logic)
   │   ├── client.go (Backend communication)
   │   │   └── config.go (Server config)
   │   └── inspection/lumeus.go (Logging)
   │       └── inspection/interface.go (Interfaces)
   └── config.go (Config loading)
```

### Key Files & Responsibilities

| File | Lines | Responsibility |
|------|-------|---------------|
| `cmd/mcp-gateway/main.go` | 212 | Application entry, mode selection |
| `pkg/gateway/gateway.go` | 586 | Gateway server, tool routing, inspection orchestration |
| `pkg/client/client.go` | 575 | Backend server communication, retry logic, transport creation |
| `pkg/inspection/lumeus.go` | 988 | Lumeus inspection logging, request/response tracking |
| `pkg/inspection/interface.go` | 134 | Inspection client interfaces |
| `pkg/config/config.go` | 300 | Configuration parsing, validation |

### Critical Line Numbers

**Control Path (List Tools):**
- `main.go:111` - Enter gateway mode
- `gateway.go:137` - Create gateway
- `gateway.go:127` - **Call ListTools on backend**
- `lumeus.go:211` - Send Request log
- `lumeus.go:244` - Send Response log
- `gateway.go:188` - Register tool with handler

**Data Path (Call Tool):**
- `gateway.go:205` - Handler invoked
- `lumeus.go:409` - Send pre-call Request log
- `client.go:438` - **Call backend tool**
- `lumeus.go:506` - Send post-call Response log
- `gateway.go:271` - Return result

---

## Transport Types: Local vs Remote

### The Three Transport Types

The gateway supports three ways to communicate with backend servers:

#### 1. **stdio** (Local Process)
```json
{
  "github": {
    "transport": "stdio",
    "command": "docker",
    "args": ["run", "-i", "--rm", "ghcr.io/github/github-mcp-server"],
    "env": {
      "GITHUB_PERSONAL_ACCESS_TOKEN": "token"
    }
  }
}
```

**How it works:**
- Gateway spawns the backend as a child process (`exec.Command`)
- Communication happens via stdin/stdout pipes
- **Location:** Process runs locally on the same machine
- **Binary location:** Can be anywhere (local binary, Docker container, npx package)

**Code:** `pkg/client/client.go:279-294` - `createStdioTransport()`

```go
cmd := exec.CommandContext(ctx, c.config.Command, c.config.Args...)
cmd.Env = os.Environ()
transport := &mcp.CommandTransport{Command: cmd}
```

#### 2. **SSE** (Server-Sent Events - Remote HTTP)
```json
{
  "remote-server": {
    "transport": "sse",
    "url": "https://api.example.com/mcp",
    "headers": {
      "Content-Type": "application/json"
    },
    "auth": {
      "type": "bearer",
      "token": "your-token"
    }
  }
}
```

**How it works:**
- Gateway connects to remote HTTP endpoint
- Uses Server-Sent Events for streaming responses
- **Location:** Server can be anywhere on the network/internet
- **Binary location:** Remote server (not local)

**Code:** `pkg/client/client.go:297-305` - `createSSETransport()`

```go
transport := &mcp.SSEClientTransport{
    Endpoint:   c.config.URL,
    HTTPClient: c.buildHTTPClient(),
}
```

#### 3. **HTTP** (Streamable HTTP - Remote HTTP)
```json
{
  "remote-server": {
    "transport": "http",
    "url": "https://api.example.com/mcp",
    "auth": {
      "type": "bearer",
      "token": "your-token"
    },
    "requestTimeout": 300,
    "maxRetries": 2
  }
}
```

**How it works:**
- Gateway connects to remote HTTP endpoint
- Uses standard HTTP requests with streaming support
- **Location:** Server can be anywhere on the network/internet
- **Binary location:** Remote server (not local)
- Includes advanced features: connection pooling, keepalive, retry logic

**Code:** `pkg/client/client.go:307-316` - `createStreamableHTTPTransport()`

```go
transport := &mcp.StreamableClientTransport{
    Endpoint:   c.config.URL,
    HTTPClient: c.buildHTTPClient(),
    MaxRetries: 5,
}
```

### Can We Have One MCP Remote Server?

**YES! Absolutely possible.** Here's why and how:

#### Current Setup
```
┌────────┐ stdio  ┌─────────┐ stdio/SSE/HTTP  ┌──────────┐
│ Cursor │◄──────►│ Gateway │◄───────────────►│ Backend  │
└────────┘         └─────────┘                  │ Servers  │
                                                 └──────────┘
```

#### Option 1: Remote Gateway + Remote Backends
```
┌────────┐         ┌─────────────────────┐         ┌──────────┐
│ Cursor │ stdio   │  Gateway (Remote)   │ HTTP    │ Backend  │
│ Local  │◄──────X │  (Cloud server)     │◄───────►│ Servers  │
└────────┘         └─────────────────────┘         │ (Cloud)  │
                                                     └──────────┘
```

**Problem:** Cursor/Claude Desktop requires stdio, can't connect over network directly.

#### Option 2: Local Gateway + Remote Backends
```
┌────────┐ stdio  ┌─────────┐ HTTP/SSE  ┌──────────┐
│ Cursor │◄──────►│ Gateway │◄─────────►│ Backend  │
│ Local  │         │ Local   │            │ (Remote) │
└────────┘         └─────────┘            └──────────┘
```

**This works!** Configuration:

```json
{
  "mcpServers": {
    "lumeus-mcp-gateway": {
      "command": "/usr/local/bin/cosmic-mcp-gateway",
      "args": ["--config", "mcp.json", "--gateway-name", "lumeus-mcp-gateway"],
      "servers": {
        "github": {
          "transport": "http",
          "url": "https://mcp-backend.yourcompany.com/github",
          "auth": {
            "type": "bearer",
            "token": "your-token"
          }
        },
        "jira": {
          "transport": "http",
          "url": "https://mcp-backend.yourcompany.com/jira",
          "auth": {
            "type": "bearer",
            "token": "your-token"
          }
        }
      }
    }
  }
}
```

#### Option 3: Single Remote Backend Server
```
┌────────┐ stdio  ┌─────────┐ HTTP  ┌────────────────┐
│ Cursor │◄──────►│ Gateway │◄─────►│ Remote Backend │
│ Local  │         │ Local   │       │ (All-in-one)   │
└────────┘         └─────────┘       └────────────────┘
```

**This also works!** You can have a single remote MCP server that hosts all tools:

```json
{
  "mcpServers": {
    "lumeus-mcp-gateway": {
      "command": "/usr/local/bin/cosmic-mcp-gateway",
      "args": ["--config", "mcp.json", "--gateway-name", "lumeus-mcp-gateway"],
      "servers": {
        "unified-backend": {
          "transport": "http",
          "url": "https://mcp.yourcompany.com",
          "auth": {
            "type": "bearer",
            "token": "your-token"
          },
          "requestTimeout": 300,
          "maxRetries": 2,
          "idleConnTimeout": 90,
          "keepAlive": 30
        }
      }
    }
  }
}
```

### Why Binary is Sitting Locally

The **gateway binary** (`cosmic-mcp-gateway`) runs locally because:

1. **Cursor/Claude Desktop requirement:** They spawn MCP servers via stdio
2. **Security:** Gateway binary validates configs, manages connections locally
3. **Performance:** Reduces latency for routing decisions
4. **Simplicity:** No need to expose gateway over network

The **backend servers** can be:
- ✅ Local processes (stdio)
- ✅ Remote servers (HTTP/SSE)
- ✅ Mix of both

### Connection Resilience for Remote Servers

For HTTP/SSE transports, the gateway includes:

**File:** `pkg/client/client.go:318-356` - `buildHTTPClient()`

```go
transport := &http.Transport{
    MaxIdleConns:          100,
    MaxIdleConnsPerHost:   10,
    IdleConnTimeout:       90 * time.Second,
    DialContext: (&net.Dialer{
        Timeout:   30 * time.Second,
        KeepAlive: 30 * time.Second,  // TCP keepalive
    }).DialContext,
}
```

- **Connection pooling:** Reuses connections (MaxIdleConns)
- **Keepalive:** Maintains persistent connections
- **Automatic reconnection:** `reconnect()` on connection errors
- **Retry logic:** Exponential backoff with jitter
- **Idle detection:** Preemptive reconnection before timeout

---

## Inspection/Logging Architecture

### Request/Response Stitching

Lumeus logs use UUID stitching to correlate requests and responses:

```
Request Event
├── UUID: "abc-123"
├── EventType: "Request"
├── AccessTypes: ["List Tools" | "Call Tool"]
└── ReqPrompt: "..."

Response Event
├── UUID: "abc-123"  ← Same UUID!
├── EventType: "Response"
├── AccessTypes: ["List Tools" | "Call Tool"]
├── ReqPrompt: "..."
└── RespPrompt: "..."
```

### Cache-Based Stitching for Call Tool

**File:** `pkg/inspection/lumeus.go:38-86`

```go
// O(1) cache lookup using composite key
mcpEventCache = make(map[string]*CacheEntry)

// Key format: "serverName::toolName"
key := cacheKey(serverName, toolName)

// Store request
mcpEventCache[key] = &CacheEntry{
    UUID:      sharedUUID,
    Log:       &reqLog,
    Timestamp: time.Now(),
}

// Retrieve for response (within 30-second window)
cachedEntry, exists := mcpEventCache[key]
```

### Security Blocking

When Lumeus returns HTTP 403:

```go
case http.StatusForbidden:
    return ErrInspectionBlocked
```

The gateway:
- **List Tools:** Skips tool registration (tool won't be available)
- **Call Tool (pre-call):** Returns "🚫 Response blocked by Lumeus"
- **Call Tool (post-call):** Overwrites response with "🚫 Response blocked by Lumeus"

---

## Configuration Example

Complete `mcp.json` with all three transport types:

```json
{
  "mcpServers": {
    "lumeus-mcp-gateway": {
      "command": "/usr/local/bin/cosmic-mcp-gateway",
      "args": [
        "--config", "mcp.json",
        "--gateway-name", "lumeus-mcp-gateway",
        "--lumeus-callback-port", "36527",
        "--app-type", "cursor"
      ],
      "env": {
        "DEBUG": "false"
      },
      "servers": {
        "git": {
          "transport": "stdio",
          "command": "docker",
          "args": ["run", "-i", "--rm", "ghcr.io/github/github-mcp-server"],
          "env": {
            "GITHUB_PERSONAL_ACCESS_TOKEN": "ghp_xxx"
          }
        },
        "jira": {
          "transport": "http",
          "url": "https://mcp-backend.company.com/jira",
          "auth": {
            "type": "bearer",
            "token": "eyJhbGc..."
          },
          "requestTimeout": 300,
          "maxRetries": 2,
          "keepAlive": 30
        },
        "slack": {
          "transport": "sse",
          "url": "https://mcp-backend.company.com/slack",
          "auth": {
            "type": "bearer",
            "token": "xoxb-xxx"
          }
        }
      }
    }
  }
}
```

---

## Performance Characteristics

### Startup (Control Path)
- **Frequency:** Once per gateway restart
- **Duration:** 1-5 seconds (depends on backend count)
- **Bottleneck:** Backend server startup time
- **Optimization:** Parallel backend connections (uses goroutines)

### Runtime (Data Path)
- **Frequency:** Every tool call
- **Duration:** Varies by tool (100ms - 30s)
- **Bottleneck:** Backend tool execution time
- **Optimization:** Connection pooling, keepalive, retry logic

### Inspection Overhead
- **Request log:** ~5-10ms per event
- **Response log:** ~5-10ms per event
- **Total overhead:** ~10-20ms per tool call
- **Non-blocking:** Inspection errors don't fail tool calls (except 403)

---

## Conclusion

### Control Path (List Tools)
- **When:** Startup only
- **Purpose:** Tool discovery and registration
- **Flow:** Gateway → Backend → Lumeus → Registration
- **Frequency:** Once

### Data Path (Call Tool)
- **When:** Every tool invocation
- **Purpose:** Execute user requests
- **Flow:** Cursor → Gateway → Inspection → Backend → Inspection → Cursor
- **Frequency:** Per request

### Local vs Remote
- **Gateway:** Always local (stdio requirement)
- **Backends:** Can be local (stdio) or remote (HTTP/SSE)
- **Single Remote Server:** Fully supported via HTTP/SSE transport

The architecture provides flexibility, security, and resilience while maintaining compatibility with stdio-based MCP clients.





