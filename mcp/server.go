package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"

	"github.com/sourcegraph/zoekt"
	"github.com/sourcegraph/zoekt/mcp/tools"
)

const (
	serverName    = "zoekt-mcp"
	serverVersion = "0.0.1"
	serverTitle   = "Zoekt MCP Server"
	serverDescription = "MCP server for searching indexed code repositories using Zoekt"
	protocolVersion = "2025-11-25"
)

// Server implements an MCP server over HTTP
type Server struct {
	searcher zoekt.Searcher
	tools    map[string]ToolHandler
}

// ToolHandler defines the interface for MCP tools
type ToolHandler interface {
	Name() string
	Description() string
	InputSchema() map[string]interface{}
	Execute(ctx context.Context, args map[string]interface{}) (*tools.ToolCallResult, error)
}

// NewServer creates a new MCP server
func NewServer(searcher zoekt.Searcher) *Server {
	s := &Server{
		searcher: searcher,
		tools:    make(map[string]ToolHandler),
	}

	// Register tools
	s.RegisterTool(tools.NewSearchTool(searcher))
	s.RegisterTool(tools.NewListRepositoriesTool(searcher))
	s.RegisterTool(tools.NewFetchContentTool(searcher))
	s.RegisterTool(tools.NewSearchGuideTool())

	return s
}

// RegisterTool registers a tool handler
func (s *Server) RegisterTool(tool ToolHandler) {
	s.tools[tool.Name()] = tool
}

// ServeHTTP handles MCP requests over HTTP
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Only accept POST requests
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Read request body
	body, err := io.ReadAll(r.Body)
	if err != nil {
		s.writeError(w, nil, InternalError, "Failed to read request body")
		return
	}
	defer r.Body.Close()

	// Parse JSON-RPC request
	var req Request
	if err := json.Unmarshal(body, &req); err != nil {
		s.writeError(w, nil, ParseError, "Invalid JSON")
		return
	}

	// Validate JSON-RPC version
	if req.JSONRPC != "2.0" {
		s.writeError(w, req.ID, InvalidRequest, "Invalid JSON-RPC version")
		return
	}

	// Handle request
	s.handleRequest(w, r.Context(), &req)
}

// handleRequest dispatches the request to the appropriate handler
func (s *Server) handleRequest(w http.ResponseWriter, ctx context.Context, req *Request) {
	var result interface{}
	var err error

	switch req.Method {
	case "initialize":
		result, err = s.handleInitialize(req)
	case "tools/list":
		result, err = s.handleToolsList(req)
	case "tools/call":
		result, err = s.handleToolCall(ctx, req)
	case "notifications/initialized":
		// Client is ready, no response needed for notifications
		return
	default:
		s.writeError(w, req.ID, MethodNotFound, fmt.Sprintf("Method not found: %s", req.Method))
		return
	}

	if err != nil {
		s.writeError(w, req.ID, InternalError, err.Error())
		return
	}

	s.writeResult(w, req.ID, result)
}

// handleInitialize handles the initialize request
func (s *Server) handleInitialize(req *Request) (interface{}, error) {
	return InitializeResult{
		ProtocolVersion: protocolVersion,
		Capabilities: ServerCapabilities{
			Tools: &ToolsCapability{},
		},
		ServerInfo: ServerInfo{
			Name:    serverName,
			Version: serverVersion,
			Title:	 serverTitle,
			Description: serverDescription,
		},
	}, nil
}

// handleToolsList handles the tools/list request
func (s *Server) handleToolsList(req *Request) (interface{}, error) {
	tools := make([]Tool, 0, len(s.tools))
	for _, handler := range s.tools {
		tools = append(tools, Tool{
			Name:        handler.Name(),
			Description: handler.Description(),
			InputSchema: handler.InputSchema(),
		})
	}

	return ToolsListResult{
		Tools: tools,
	}, nil
}

// handleToolCall handles the tools/call request
func (s *Server) handleToolCall(ctx context.Context, req *Request) (interface{}, error) {
	// Parse params
	params, ok := req.Params.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("invalid params type")
	}

	// Get tool name
	toolName, ok := params["name"].(string)
	if !ok {
		return nil, fmt.Errorf("missing or invalid tool name")
	}

	// Find tool handler
	handler, exists := s.tools[toolName]
	if !exists {
		return nil, fmt.Errorf("tool not found: %s", toolName)
	}

	// Get arguments
	args, _ := params["arguments"].(map[string]interface{})
	if args == nil {
		args = make(map[string]interface{})
	}

	// Execute tool
	result, err := handler.Execute(ctx, args)
	if err != nil {
		log.Printf("Tool %s failed: %v", toolName, err)
		return &tools.ToolCallResult{
			Content: []tools.ContentItem{
				{
					Type: "text",
					Text: fmt.Sprintf("Error: %v", err),
				},
			},
			IsError: true,
		}, nil
	}

	return result, nil
}

// writeResult writes a successful JSON-RPC response
func (s *Server) writeResult(w http.ResponseWriter, id interface{}, result interface{}) {
	resp := Response{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		log.Printf("Failed to encode response: %v", err)
	}
}

// writeError writes a JSON-RPC error response
func (s *Server) writeError(w http.ResponseWriter, id interface{}, code int, message string) {
	resp := Response{
		JSONRPC: "2.0",
		ID:      id,
		Error: &Error{
			Code:    code,
			Message: message,
		},
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK) // JSON-RPC errors still return 200
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		log.Printf("Failed to encode error response: %v", err)
	}
}
