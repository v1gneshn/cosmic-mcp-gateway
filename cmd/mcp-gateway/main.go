package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/okulis/cosmic-mcp-gateway/pkg/client"
	"github.com/okulis/cosmic-mcp-gateway/pkg/config"
	"github.com/okulis/cosmic-mcp-gateway/pkg/gateway"
	"github.com/okulis/cosmic-mcp-gateway/pkg/logger"
)

var (
	// Build variables (set via ldflags)
	Version   = "dev"
	Commit    = "unknown"
	BuildDate = "unknown"
	BuildEnv  = "dev"
)

func main() {

	var (
		configFile   = flag.String("config", "mcp.json", "Path to MCP configuration file (JSON or TOML)")
		mcpJsonPath  = flag.String("mcp-json-path", "", "Path to MCP configuration file (JSON or TOML, auto-detected, for gateway mode)")
		gatewayName  = flag.String("gateway-name", "lumeus-mcp-gateway", "Name of the gateway configuration in config file")
		callbackPort = flag.String("lumeus-callback-port", "", "Callback port for Lumeus inspection (overrides LUMEUS_CALLBACK_PORT env var)")
		appType      = flag.String("app-type", "", "Application type to determine proxy URL (optional)")
		showVersion  = flag.Bool("version", false, "Show version information")
		debug        = flag.Bool("debug", false, "Enable debug logging")
		logFile      = flag.String("log-file", "", "Path to log file")
		noConsole    = flag.Bool("no-console", false, "Disable console logging")
		listOnly     = flag.Bool("list-only", false, "Only list tools and exit (client mode)")
	)
	flag.Parse()

	// Determine callback port: use flag value if provided, otherwise fall back to environment variable
	// This supports backward compatibility with mcp.json files that use env: { "LUMEUS_CALLBACK_PORT": "38452" }
	resolvedCallbackPort := *callbackPort
	if resolvedCallbackPort == "" {
		resolvedCallbackPort = os.Getenv("LUMEUS_CALLBACK_PORT")
	}

	// If log file is not set, use the default log file.
	if *logFile == "" {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to get user home directory to set default log path: %v\n", err)
		} else if homeDir != "" {
			*logFile = filepath.Join(homeDir, ".lumeus", "mcp-gateway.log")
		}
	}

	if *showVersion {
		fmt.Printf("MCP Gateway\nVersion: %s\nCommit: %s\nBuild Date: %s\nEnvironment: %s\n",
			Version, Commit, BuildDate, BuildEnv)
		os.Exit(0)
	}

	// Create context for the application
	ctx := context.Background()

	// Initialize logger
	logConfig := logger.DefaultConfig()

	// Check for debug flag or DEBUG environment variable
	debugEnabled := *debug || os.Getenv("DEBUG") == "true" || os.Getenv("DEBUG") == "1"
	logConfig.DebugLevel = debugEnabled
	logConfig.LogFile = *logFile
	logConfig.ConsoleLog = !*noConsole

	if err := logger.Initialize(logConfig); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer logger.Close()

	// Determine which config file to use
	configPath := *configFile
	if *mcpJsonPath != "" {
		configPath = *mcpJsonPath
	}

	// Log version information at startup
	logger.Info(ctx, "Starting MCP Gateway - Version: %s, Commit: %s, Build Date: %s, Environment: %s",
		Version, Commit, BuildDate, BuildEnv)

	// Log debug status
	if debugEnabled {
		logger.Debug(ctx, "Debug logging enabled via %s", func() string {
			if *debug {
				return "--debug flag"
			}
			return "DEBUG environment variable"
		}())
		logger.Debug(ctx, "Log configuration: LogFile=%s, ConsoleLog=%t, DebugLevel=%t",
			logConfig.LogFile, logConfig.ConsoleLog, logConfig.DebugLevel)
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		logger.Fatal(ctx, "Failed to read config file: %v", err)
	}

	// Determine mode of operation
	if *mcpJsonPath != "" || len(os.Args) > 1 && !*listOnly {
		// Gateway mode - run as MCP server
		if err := runGatewayMode(ctx, cfg, *gatewayName, resolvedCallbackPort, *appType); err != nil {
			logger.Fatal(ctx, "Gateway mode failed: %v", err)
		}
	} else {
		// Client mode - list tools from servers
		if err := runClientMode(ctx, cfg, *appType); err != nil {
			logger.Fatal(ctx, "Client mode failed: %v", err)
		}
	}

	logger.Info(ctx, "MCP Gateway shutdown complete")
}

// runGatewayMode runs the application as an MCP gateway server
func runGatewayMode(ctx context.Context, cfg *config.MCPConfig, gatewayName string, callbackPort string, appType string) error {
	logger.Info(ctx, "Running in Gateway Mode")

	// Extract servers from gateway configuration
	servers, err := config.GetGatewayServers(cfg, gatewayName)
	if err != nil {
		return fmt.Errorf("failed to get gateway servers: %w", err)
	}

	logger.Info(ctx, "Gateway mode: loaded %d backend servers from configuration", len(servers))

	// Create and run the gateway
	gateway, err := gateway.NewMCPGateway(ctx, gatewayName, servers, callbackPort, appType)
	if err != nil {
		return fmt.Errorf("failed to create gateway: %w", err)
	}
	defer gateway.Close()

	logger.Info(ctx, "Starting MCP Gateway server with %d backend servers", gateway.GetServerCount())
	logger.Info(ctx, "Connected servers: %v", gateway.GetServerNames())

	// Run the gateway server over stdio
	return gateway.RunStdio(ctx)
}

// runClientMode runs the application in client mode (list tools from servers)
func runClientMode(ctx context.Context, cfg *config.MCPConfig, appType string) error {
	logger.Info(ctx, "Running in Client Mode")

	var totalTools int
	for gatewayName, gatewayConfig := range cfg.Servers {
		if len(gatewayConfig.Servers) > 0 {
			logger.Info(ctx, "Processing gateway: %s with %d servers", gatewayName, len(gatewayConfig.Servers))

			for serverName, serverConfig := range gatewayConfig.Servers {
				if err := connectAndListTools(ctx, serverName, serverConfig, appType); err != nil {
					logger.Error(ctx, "Error with server %s: %v", serverName, err)
				} else {
					totalTools++
				}
			}
		} else {
			// Legacy format - treat as direct server configuration
			logger.Warn(ctx, "Legacy server configuration detected for %s", gatewayName)
		}
	}

	logger.Info(ctx, "Client mode completed - processed %d servers", totalTools)
	return nil
}

// connectAndListTools connects to a server and lists its tools (client mode)
func connectAndListTools(ctx context.Context, serverName string, serverConfig config.ServerConfig, appType string) error {
	logger.Info(ctx, "Connecting to server %s", serverName)

	mcpClient, err := client.New(ctx, serverName, serverConfig)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}
	defer mcpClient.Close()

	if err := mcpClient.Initialize(ctx); err != nil {
		return fmt.Errorf("failed to initialize: %w", err)
	}

	tools, err := mcpClient.ListTools(ctx)
	if err != nil {
		return fmt.Errorf("failed to list tools: %w", err)
	}

	logger.Info(ctx, "Tools discovered for %s: %d tools", serverName, len(tools))

	// Print to console for user visibility
	fmt.Printf("\n=== %s ===\n", serverName)
	fmt.Printf("Tools: %d available\n", len(tools))
	for _, tool := range tools {
		fmt.Printf("  - %s_%s", serverName, tool.Name) // Show with gateway prefix
		if tool.Description != "" {
			fmt.Printf(": %s", tool.Description)
		}
		fmt.Println()

		logger.Debug(ctx, "Tool: %s/%s - %s", serverName, tool.Name, tool.Description)
	}

	return nil
}
