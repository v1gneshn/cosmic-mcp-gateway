# MCP Gateway

A simple Golang gateway for Model Context Protocol (MCP) servers that reads configuration from `mcp.json` and lists available tools from each configured server.

## Features

- Reads MCP server configurations from `mcp.json`
- Spawns MCP server processes
- Communicates via JSON-RPC over stdio
- Initializes connections with each server
- Lists available tools from each server

## Configuration

Create an `mcp.json` file with your MCP server configurations:

```json
{
  "mcpServers": {
    "server-name": {
      "command": "command-to-run",
      "args": ["arg1", "arg2"],
      "env": {
        "ENV_VAR": "value"
      }
    }
  }
}
```

## Running

```bash
make build
```

The gateway will:
1. Read the `mcp.json` configuration
2. Start each configured MCP server
3. Initialize the connection
4. List all available tools
5. Display the results

## Example Output

```
Found 3 MCP servers in configuration

Connecting to server: filesystem
  Command: npx [@modelcontextprotocol/server-filesystem /tmp]
  Available tools (3):
    - read_file: Read a file from the filesystem
    - write_file: Write to a file in the filesystem
    - list_directory: List directory contents

Connecting to server: github
  Command: npx [@modelcontextprotocol/server-github]
  Available tools (2):
    - get_repo: Get repository information
    - search_code: Search code in repositories
```

## Dependencies

- Go 1.21 or higher
- MCP servers (installed via npm/npx)

## MCP Protocol

This implementation follows the Model Context Protocol specification for:
- JSON-RPC 2.0 communication
- Initialize handshake
- Tool discovery via `tools/list` method
- MCP Tool calls