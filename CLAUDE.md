# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

MCP Gateway - A Golang-based gateway for Model Context Protocol (MCP) servers that manages multiple MCP server connections and provides a unified interface to interact with them.

## Development Commands

### Build
```bash
go build -o mcp-gateway main.go
```

### Run
```bash
go run main.go
# Or after building:
./mcp-gateway
```

### Test
```bash
go test ./...
```

### Format
```bash
go fmt ./...
```

### Lint
```bash
golangci-lint run
```

## Architecture

### Core Components

1. **MCPClient** - Manages individual MCP server connections
   - Handles process spawning and stdio communication
   - Implements JSON-RPC 2.0 protocol over stdio
   - Manages request/response correlation with IDs
   - Thread-safe request handling

2. **Configuration** - JSON-based server configuration
   - Reads from `mcp.json` file
   - Supports command, args, and environment variables per server

3. **JSON-RPC Communication**
   - Implements MCP protocol handshake (initialize/initialized)
   - Supports tool discovery via `tools/list` method
   - Line-delimited JSON messages over stdio

### Key Design Patterns

- **Process Management**: Each MCP server runs as a child process with stdio pipes
- **Concurrent Request Handling**: Mutex-protected request/response handling
- **Error Logging**: Stderr from servers is captured and logged
- **Graceful Shutdown**: Proper cleanup of child processes on exit

## MCP Protocol Implementation

The gateway implements the Model Context Protocol specification:
- Protocol version: "2024-11-05"
- Communication: JSON-RPC 2.0 over stdio
- Required methods: initialize, notifications/initialized, tools/list

## Configuration Format

The `mcp.json` file structure:
```json
{
  "mcpServers": {
    "server-name": {
      "command": "executable",
      "args": ["arg1", "arg2"],
      "env": {"KEY": "value"}
    }
  }
}