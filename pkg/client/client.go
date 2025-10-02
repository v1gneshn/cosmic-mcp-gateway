package client

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/okulis-ai/cosmic-mcp-gateway/pkg/config"
	"github.com/okulis-ai/cosmic-mcp-gateway/pkg/types"
)

type MCPClient struct {
	name      string
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    io.ReadCloser
	stderr    io.ReadCloser
	scanner   *bufio.Scanner
	mu        sync.Mutex
	idCounter int64
}

func New(name string, cfg config.ServerConfig) (*MCPClient, error) {
	cmd := exec.Command(cfg.Command, cfg.Args...)

	for key, value := range cfg.Env {
		cmd.Env = append(os.Environ(), fmt.Sprintf("%s=%s", key, value))
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("failed to create stdin pipe: %w", err)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("failed to create stdout pipe: %w", err)
	}

	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("failed to create stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start command: %w", err)
	}

	client := &MCPClient{
		name:    name,
		cmd:     cmd,
		stdin:   stdin,
		stdout:  stdout,
		stderr:  stderr,
		scanner: bufio.NewScanner(stdout),
	}

	go client.logStderr()

	return client, nil
}

func (c *MCPClient) Name() string {
	return c.name
}

func (c *MCPClient) logStderr() {
	scanner := bufio.NewScanner(c.stderr)
	for scanner.Scan() {
		log.Printf("[%s stderr] %s", c.name, scanner.Text())
	}
}

func (c *MCPClient) nextID() int64 {
	return atomic.AddInt64(&c.idCounter, 1)
}

func (c *MCPClient) SendRequest(method string, params interface{}) (*types.JSONRPCResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	request := types.JSONRPCRequest{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
		ID:      c.nextID(),
	}

	data, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	if _, err := c.stdin.Write(append(data, '\n')); err != nil {
		return nil, fmt.Errorf("failed to write request: %w", err)
	}

	for c.scanner.Scan() {
		line := c.scanner.Bytes()

		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}

		var response types.JSONRPCResponse
		if err := json.Unmarshal(line, &response); err != nil {
			log.Printf("[%s] Failed to parse response: %s", c.name, line)
			continue
		}

		if response.ID == request.ID {
			return &response, nil
		}
	}

	if err := c.scanner.Err(); err != nil {
		return nil, fmt.Errorf("scanner error: %w", err)
	}

	return nil, fmt.Errorf("no response received")
}

func (c *MCPClient) Initialize() error {
	params := map[string]interface{}{
		"protocolVersion": "2024-11-05",
		"clientInfo": map[string]string{
			"name":    "mcp-gateway",
			"version": "0.1.0",
		},
		"capabilities": map[string]interface{}{},
	}

	response, err := c.SendRequest("initialize", params)
	if err != nil {
		return fmt.Errorf("initialize request failed: %w", err)
	}

	if response.Error != nil {
		return fmt.Errorf("initialize error: %s", response.Error.Message)
	}

	response, err = c.SendRequest("notifications/initialized", nil)
	if err != nil {
		log.Printf("[%s] Warning: initialized notification failed: %v", c.name, err)
	}

	return nil
}

func (c *MCPClient) ListTools() ([]types.Tool, error) {
	response, err := c.SendRequest("tools/list", nil)
	if err != nil {
		return nil, fmt.Errorf("list tools request failed: %w", err)
	}

	if response.Error != nil {
		return nil, fmt.Errorf("list tools error: %s", response.Error.Message)
	}

	var result types.ListToolsResult
	if err := json.Unmarshal(response.Result, &result); err != nil {
		return nil, fmt.Errorf("failed to parse tools result: %w", err)
	}

	return result.Tools, nil
}

func (c *MCPClient) Close() error {
	c.stdin.Close()
	c.stdout.Close()
	c.stderr.Close()

	done := make(chan error, 1)
	go func() {
		done <- c.cmd.Wait()
	}()

	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		c.cmd.Process.Kill()
		return fmt.Errorf("timeout waiting for process to exit")
	}
}