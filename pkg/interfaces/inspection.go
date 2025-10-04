package interfaces

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:generate mockery --name=InspectionClient --output=../mocks --outpkg=mocks

// InspectionClient represents the interface for inspection client operations
type InspectionClient interface {
	// InspectListTools inspects a list tools response
	InspectListTools(ctx context.Context, serverName string, tools []*mcp.Tool) error
	
	// InspectCallTool inspects a tool call request and response
	InspectCallTool(ctx context.Context, serverName string, toolName string, request *mcp.CallToolRequest, response *mcp.CallToolResult) error
	
	// IsEnabled checks if inspection is enabled
	IsEnabled() bool
	
	// GetName returns the name of the inspection client
	GetName() string
}

//go:generate mockery --name=LumeusAPI --output=../mocks --outpkg=mocks

// LumeusAPI represents the interface for Lumeus backend API operations
type LumeusAPI interface {
	// SendInspectionRequest sends inspection logs to the Lumeus backend
	SendInspectionRequest(ctx context.Context, logs []LumeusUserActivityLog) error
	
	// IsHealthy checks if the Lumeus backend is healthy
	IsHealthy(ctx context.Context) error
}

// LumeusUserActivityLog represents the structure expected by the Lumeus backend endpoint
type LumeusUserActivityLog struct {
	// Core identification (Always Present)
	UUID      string `json:"uuid"`
	EventType string `json:"event_type"` // "Request" | "Response"
	Source    string `json:"source"`     // Fixed: "api2.cursor.sh"

	// Content data (Variable by Event Type)
	ReqPrompt  string  `json:"req_prompt"`            // Formatted request content (always present)
	RespPrompt *string `json:"resp_prompt,omitempty"` // Response content (null for Request events)

	// Security context (AI Analysis Fields)
	FinalAction             string   `json:"final_action"`              // "Monitor" | "deny"
	FirewallPolicyApplied   bool     `json:"firewall_policy_applied"`   // Guardrail enforcement status
	AccessTypes             []string `json:"access_types"`              // Operation type classification
	Detections              []string `json:"detections,omitempty"`      // Security threat indicators

	// System metadata
	Host  string `json:"host"`  // System hostname
	Model string `json:"model"` // Fixed: "gpt4o"

	// Schema-required null fields (Legacy Compatibility)
	Temperature               *float64      `json:"temperature"`
	PromptTokens              *int          `json:"prompt_tokens"`
	CompletionTokens          *int          `json:"completion_tokens"`
	Filename                  *string       `json:"filename"`
	Vendor                    *string       `json:"vendor"`
	LogAction                 int           `json:"logAction"`
	Serial                    *string       `json:"serial"`
	UserProviderType          *string       `json:"user_provider_type"`
	ActivityAdditionalDetails []interface{} `json:"activity_additional_details"`
}

// LumeusInspectionRequest represents the complete request to the Lumeus inspection endpoint
type LumeusInspectionRequest struct {
	UserActivityLogs []LumeusUserActivityLog `json:"user_activity_logs"`
}

// LumeusInspectionResponse represents the response from the Lumeus inspection endpoint
type LumeusInspectionResponse struct {
	Status  string `json:"status,omitempty"`
	Message string `json:"message,omitempty"`
}