package client

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/okulis/cosmic-mcp-gateway/pkg/config"
	"github.com/okulis/cosmic-mcp-gateway/pkg/interfaces"
	"github.com/okulis/cosmic-mcp-gateway/pkg/logger"
	"github.com/okulis/cosmic-mcp-gateway/pkg/types"
)

// Compile-time check to ensure MCPClient implements interfaces.MCPServer
var _ interfaces.MCPServer = (*MCPClient)(nil)

type MCPClient struct {
	name         string
	config       config.ServerConfig
	client       *mcp.Client
	session      *mcp.ClientSession
	transport    mcp.Transport
	sessionMutex sync.RWMutex // Protects session during reconnection
	lastUsedTime time.Time    // Track last successful operation
}

// isConnectionError checks if an error is a connection-related error that might benefit from retry
func isConnectionError(err error) bool {
	if err == nil {
		return false
	}

	// Check for standard errors using errors.Is
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}

	// Check for EOF
	if errors.Is(err, io.EOF) {
		return true
	}

	// Check for network errors using errors.As
	var netErr *net.OpError
	if errors.As(err, &netErr) {
		return true
	}

	// Check for syscall errors
	var syscallErr *os.SyscallError
	if errors.As(err, &syscallErr) {
		// Check for specific syscall errors
		if errors.Is(syscallErr.Err, syscall.ECONNRESET) ||
			errors.Is(syscallErr.Err, syscall.EPIPE) ||
			errors.Is(syscallErr.Err, syscall.ECONNREFUSED) {
			return true
		}
	}

	// Fallback to string matching for library-specific errors
	errStr := err.Error()
	if strings.Contains(errStr, "connection closed") ||
		strings.Contains(errStr, "client is closing") ||
		strings.Contains(errStr, "use of closed network connection") {
		return true
	}

	return false
}

// reconnect attempts to recreate the session with the backend server
func (c *MCPClient) reconnect(ctx context.Context) error {
	c.sessionMutex.Lock()
	defer c.sessionMutex.Unlock()

	logger.Warn(ctx, "Attempting to reconnect to server %s", c.name)

	// Close existing session if present
	if c.session != nil {
		c.session.Close()
		c.session = nil
	}

	// For SSE/HTTP transports, we need to recreate the transport to get a fresh connection
	if c.config.Transport == config.TransportSSE || c.config.Transport == config.TransportHTTP {
		var transport mcp.Transport
		var err error

		switch c.config.Transport {
		case config.TransportSSE:
			transport, err = c.createSSETransport(ctx)
		case config.TransportHTTP:
			transport, err = c.createStreamableHTTPTransport(ctx)
		}

		if err != nil {
			return fmt.Errorf("failed to recreate transport during reconnect: %w", err)
		}

		c.transport = transport
	}

	// Reconnect with the transport
	session, err := c.client.Connect(ctx, c.transport, &mcp.ClientSessionOptions{})
	if err != nil {
		return fmt.Errorf("failed to reconnect: %w", err)
	}

	c.session = session
	c.lastUsedTime = time.Now()
	logger.Info(ctx, "Successfully reconnected to server %s", c.name)

	return nil
}

// ensureConnected checks if the connection is healthy and reconnects if needed
func (c *MCPClient) ensureConnected(ctx context.Context) error {
	c.sessionMutex.RLock()
	session := c.session
	c.sessionMutex.RUnlock()

	if session == nil {
		// Session is nil, need to reconnect
		return c.reconnect(ctx)
	}

	// For SSE/HTTP connections, check if it's been idle too long (half of idle timeout)
	if c.config.Transport == config.TransportSSE || c.config.Transport == config.TransportHTTP {
		idleThreshold := time.Duration(*c.config.IdleConnTimeout/2) * time.Second
		if time.Since(c.lastUsedTime) > idleThreshold {
			logger.Debug(ctx, "Connection to %s has been idle for %v, preemptively reconnecting",
				c.name, time.Since(c.lastUsedTime))
			if err := c.reconnect(ctx); err != nil {
				logger.Warn(ctx, "Preemptive reconnection failed, will retry on actual error: %v", err)
				// Don't fail here, let the actual operation attempt and handle the error
			}
		}
	}

	return nil
}

// withRetry executes an operation with retry logic for connection errors
func (c *MCPClient) withRetry(ctx context.Context, operationName string, resourceIdentifier string, operation func() error) error {
	// Ensure we have a valid connection before attempting the operation
	if err := c.ensureConnected(ctx); err != nil {
		logger.Warn(ctx, "Failed to ensure connection for %s %s: %v", operationName, resourceIdentifier, err)
		// Continue anyway, the operation retry logic will handle it
	}

	maxRetries := *c.config.MaxRetries
	var lastErr error

	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			logger.Warn(ctx, "Retrying %s for %s on server %s (attempt %d/%d) after connection error",
				operationName, resourceIdentifier, c.name, attempt+1, maxRetries+1)

			// Attempt reconnection before retry for SSE/HTTP
			if c.config.Transport == config.TransportSSE || c.config.Transport == config.TransportHTTP {
				if reconnectErr := c.reconnect(ctx); reconnectErr != nil {
					logger.Warn(ctx, "Reconnection attempt failed: %v", reconnectErr)
					// Continue with retry anyway, maybe the connection will work
				}
			}

			// Exponential backoff with jitter: 1s, 2s, 4s...
			backoff := time.Duration(1<<uint(attempt-1)) * time.Second

			// Generate cryptographically secure random jitter (up to 25% of backoff)
			var jitterBytes [8]byte
			if _, err := rand.Read(jitterBytes[:]); err == nil {
				jitterVal := binary.BigEndian.Uint64(jitterBytes[:])
				jitter := time.Duration(jitterVal % uint64(backoff/4))
				backoff += jitter
			}

			logger.Debug(ctx, "Backing off for %v before retry", backoff)
			time.Sleep(backoff)
		}

		// Update last used time before operation
		c.sessionMutex.Lock()
		c.lastUsedTime = time.Now()
		c.sessionMutex.Unlock()

		err := operation()
		if err == nil {
			// Success
			return nil
		}

		lastErr = err

		// If it's a connection error, we can retry
		if isConnectionError(err) {
			logger.Warn(ctx, "Connection error detected for %s %s on server %s: %v",
				operationName, resourceIdentifier, c.name, err)
			continue
		}

		// Not a connection error - return immediately
		return err
	}

	// All retries exhausted
	return fmt.Errorf("%s for %s failed after %d retries: %w", operationName, resourceIdentifier, maxRetries, lastErr)
}

func New(ctx context.Context, name string, cfg config.ServerConfig) (*MCPClient, error) {
	// Validate and normalize the config (this sets defaults like stdio transport)
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid server config: %w", err)
	}

	logger.Debug(ctx, "Creating MCP client for %s using %s transport", name, cfg.Transport)

	mcpClient := &MCPClient{
		name:   name,
		config: cfg,
	}

	// Create MCP client
	implementation := &mcp.Implementation{
		Name:    "cosmic-mcp-gateway",
		Version: "1.0.0",
	}
	mcpClient.client = mcp.NewClient(implementation, nil)

	// Create appropriate transport and connect
	var transport mcp.Transport
	var err error

	switch cfg.Transport {
	case config.TransportStdio:
		transport, err = mcpClient.createStdioTransport(ctx)
	case config.TransportSSE:
		transport, err = mcpClient.createSSETransport(ctx)
	case config.TransportHTTP:
		transport, err = mcpClient.createStreamableHTTPTransport(ctx)
	default:
		return nil, fmt.Errorf("unsupported transport type: %s", cfg.Transport)
	}

	if err != nil {
		return nil, fmt.Errorf("failed to create %s transport: %w", cfg.Transport, err)
	}

	// Store transport for potential reconnections
	mcpClient.transport = transport

	// Connect to the server
	session, err := mcpClient.client.Connect(ctx, transport, &mcp.ClientSessionOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to server: %w", err)
	}

	mcpClient.session = session
	mcpClient.lastUsedTime = time.Now()
	logger.Debug(ctx, "Successfully connected to MCP server %s", name)

	return mcpClient, nil
}

func (c *MCPClient) createStdioTransport(ctx context.Context) (mcp.Transport, error) {
	// Create command
	cmd := exec.CommandContext(ctx, c.config.Command, c.config.Args...)

	// Set environment variables
	cmd.Env = os.Environ()
	for key, value := range c.config.Env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", key, value))
	}

	// Use CommandTransport for stdio communication
	transport := &mcp.CommandTransport{
		Command: cmd,
	}

	return transport, nil
}

func (c *MCPClient) createSSETransport(ctx context.Context) (mcp.Transport, error) {
	// Create SSE client transport
	transport := &mcp.SSEClientTransport{
		Endpoint:   c.config.URL,
		HTTPClient: c.buildHTTPClient(),
	}

	return transport, nil
}

func (c *MCPClient) createStreamableHTTPTransport(ctx context.Context) (mcp.Transport, error) {
	// Create streamable HTTP client transport
	transport := &mcp.StreamableClientTransport{
		Endpoint:   c.config.URL,
		HTTPClient: c.buildHTTPClient(),
		MaxRetries: 5, // Default retry count
	}

	return transport, nil
}

func (c *MCPClient) buildHTTPClient() *http.Client {
	// Create custom transport with proper timeout and keepalive settings
	transport := &http.Transport{
		// Connection pool settings
		MaxIdleConns:        *c.config.MaxIdleConns,
		MaxIdleConnsPerHost: *c.config.MaxIdleConnsPerHost,
		MaxConnsPerHost:     *c.config.MaxConnsPerHost,
		IdleConnTimeout:     time.Duration(*c.config.IdleConnTimeout) * time.Second,

		// Keepalive settings to prevent connection timeouts
		DisableKeepAlives: false,

		// Dial settings with keepalive
		DialContext: (&net.Dialer{
			Timeout:   time.Duration(*c.config.DialTimeout) * time.Second,
			KeepAlive: time.Duration(*c.config.KeepAlive) * time.Second,
		}).DialContext,

		// TLS handshake timeout
		TLSHandshakeTimeout: time.Duration(*c.config.TLSHandshakeTimeout) * time.Second,

		// Response header timeout
		ResponseHeaderTimeout: time.Duration(*c.config.ResponseHeaderTimeout) * time.Second,

		// Expect continue timeout
		ExpectContinueTimeout: time.Duration(*c.config.ExpectContinueTimeout) * time.Second,
	}

	client := &http.Client{
		Timeout: time.Duration(*c.config.RequestTimeout) * time.Second,
		// Wrap transport to add authentication headers
		Transport: &authTransport{
			base:   transport,
			config: c.config,
		},
	}

	return client
}

// authTransport wraps http.RoundTripper to add authentication headers
type authTransport struct {
	base   http.RoundTripper
	config config.ServerConfig
}

func (t *authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Clone request to avoid modifying the original
	reqCopy := req.Clone(req.Context())

	// Add configured headers
	for k, v := range t.config.Headers {
		reqCopy.Header.Set(k, v)
	}

	// Add authentication headers
	if t.config.Auth != nil {
		switch t.config.Auth.Type {
		case "bearer":
			reqCopy.Header.Set("Authorization", "Bearer "+t.config.Auth.Token)
		case "basic":
			reqCopy.SetBasicAuth(t.config.Auth.User, t.config.Auth.Pass)
		}
	}

	return t.base.RoundTrip(reqCopy)
}

func (c *MCPClient) Name() string {
	return c.name
}

func (c *MCPClient) Initialize(ctx context.Context) error {
	logger.Debug(ctx, "MCP client for %s already initialized during connection", c.name)
	// The connection process already handles initialization
	return nil
}

func (c *MCPClient) ListTools(ctx context.Context) ([]types.Tool, error) {
	logger.Debug(ctx, "Listing tools for %s", c.name)

	// Call list tools using the session
	response, err := c.session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		return nil, fmt.Errorf("failed to list tools: %w", err)
	}

	// Convert from SDK types to our types
	var tools []types.Tool
	for _, tool := range response.Tools {
		convertedTool := types.Tool{
			Name:        tool.Name,
			Description: tool.Description,
		}

		// Convert input schema if present
		if tool.InputSchema != nil {
			// Need to handle the input schema conversion properly
			if schemaBytes, ok := tool.InputSchema.([]byte); ok {
				convertedTool.InputSchema = schemaBytes
			} else {
				// If it's not []byte, marshal it to JSON
				if schemaData, err := json.Marshal(tool.InputSchema); err == nil {
					convertedTool.InputSchema = schemaData
				}
			}
		}

		tools = append(tools, convertedTool)
	}

	logger.Debug(ctx, "Found %d tools for %s", len(tools), c.name)
	return tools, nil
}

func (c *MCPClient) CallTool(ctx context.Context, request types.CallToolRequest) (*types.CallToolResult, error) {
	logger.Debug(ctx, "Calling tool %s on server %s", request.Name, c.name)

	var result *types.CallToolResult
	err := c.withRetry(ctx, "tool call", request.Name, func() error {
		response, err := c.session.CallTool(ctx, &mcp.CallToolParams{
			Name:      request.Name,
			Arguments: request.Arguments,
		})
		if err != nil {
			return fmt.Errorf("failed to call tool %s: %w", request.Name, err)
		}

		// Convert mcp.CallToolResult to types.CallToolResult
		result = &types.CallToolResult{
			Content: response.Content,
			IsError: response.IsError,
		}
		return nil
	})

	return result, err
}

func (c *MCPClient) ListResources(ctx context.Context) ([]types.Resource, error) {
	logger.Debug(ctx, "Listing resources for %s", c.name)

	response, err := c.session.ListResources(ctx, &mcp.ListResourcesParams{})
	if err != nil {
		return nil, fmt.Errorf("failed to list resources: %w", err)
	}

	resources := make([]types.Resource, 0, len(response.Resources))
	for _, res := range response.Resources {
		resource := types.Resource{
			URI:         res.URI,
			Name:        res.Name,
			Description: res.Description,
			MIMEType:    res.MIMEType,
		}
		resources = append(resources, resource)
	}

	logger.Debug(ctx, "Found %d resources for %s", len(resources), c.name)
	return resources, nil
}

func (c *MCPClient) ReadResource(ctx context.Context, request types.ReadResourceRequest) (*types.ReadResourceResult, error) {
	logger.Debug(ctx, "Reading resource %s from server %s", request.URI, c.name)

	var result *types.ReadResourceResult
	err := c.withRetry(ctx, "read resource", request.URI, func() error {
		response, err := c.session.ReadResource(ctx, &mcp.ReadResourceParams{
			URI: request.URI,
		})
		if err != nil {
			return fmt.Errorf("failed to read resource %s: %w", request.URI, err)
		}

		// Log what we received from the backend
		logger.Debug(ctx, "Received %d contents from backend for %s", len(response.Contents), request.URI)
		if len(response.Contents) > 0 {
			logger.Debug(ctx, "First content: URI=%s, MIMEType=%s, Text length=%d",
				response.Contents[0].URI, response.Contents[0].MIMEType, len(response.Contents[0].Text))
		}

		result = &types.ReadResourceResult{
			Contents: response.Contents,
		}
		return nil
	})

	return result, err
}

func (c *MCPClient) ListPrompts(ctx context.Context) ([]types.Prompt, error) {
	logger.Debug(ctx, "Listing prompts for %s", c.name)

	response, err := c.session.ListPrompts(ctx, &mcp.ListPromptsParams{})
	if err != nil {
		return nil, fmt.Errorf("failed to list prompts: %w", err)
	}

	prompts := make([]types.Prompt, 0, len(response.Prompts))
	for _, p := range response.Prompts {
		args := make([]types.PromptArgument, 0, len(p.Arguments))
		for _, arg := range p.Arguments {
			args = append(args, types.PromptArgument{
				Name:        arg.Name,
				Description: arg.Description,
				Required:    arg.Required,
			})
		}

		prompt := types.Prompt{
			Name:        p.Name,
			Description: p.Description,
			Arguments:   args,
		}
		prompts = append(prompts, prompt)
	}

	logger.Debug(ctx, "Found %d prompts for %s", len(prompts), c.name)
	return prompts, nil
}

func (c *MCPClient) GetPrompt(ctx context.Context, request types.GetPromptRequest) (*types.GetPromptResult, error) {
	logger.Debug(ctx, "Getting prompt %s from server %s", request.Name, c.name)

	var result *types.GetPromptResult
	err := c.withRetry(ctx, "get prompt", request.Name, func() error {
		response, err := c.session.GetPrompt(ctx, &mcp.GetPromptParams{
			Name:      request.Name,
			Arguments: request.Arguments,
		})
		if err != nil {
			return fmt.Errorf("failed to get prompt %s: %w", request.Name, err)
		}

		result = &types.GetPromptResult{
			Description: response.Description,
			Messages:    response.Messages,
		}
		return nil
	})

	return result, err
}

func (c *MCPClient) Close() error {
	logger.Debug(context.Background(), "Closing MCP client for %s", c.name)

	if c.session != nil {
		if err := c.session.Close(); err != nil {
			logger.Warn(context.Background(), "Error closing session for %s: %v", c.name, err)
			return err
		}
	}

	logger.Debug(context.Background(), "Successfully closed MCP client for %s", c.name)
	return nil
}
