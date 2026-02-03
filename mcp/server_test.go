package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sourcegraph/zoekt"
	"github.com/sourcegraph/zoekt/query"
)

// mockSearcher implements zoekt.Searcher for testing, allowing functions to be
// defined for Search and List methods.
type mockSearcher struct {
	searchFunc func(ctx context.Context, q query.Q, opts *zoekt.SearchOptions) (*zoekt.SearchResult, error)
	listFunc   func(ctx context.Context, q query.Q, opts *zoekt.ListOptions) (*zoekt.RepoList, error)
}

func (m *mockSearcher) Search(ctx context.Context, q query.Q, opts *zoekt.SearchOptions) (*zoekt.SearchResult, error) {
	if m.searchFunc != nil {
		return m.searchFunc(ctx, q, opts)
	}
	return &zoekt.SearchResult{
		Files: []zoekt.FileMatch{
			{
				FileName:   "test.go",
				Repository: "test-repo",
				Language:   "Go",
			},
		},
	}, nil
}

func (m *mockSearcher) List(ctx context.Context, q query.Q, opts *zoekt.ListOptions) (*zoekt.RepoList, error) {
	if m.listFunc != nil {
		return m.listFunc(ctx, q, opts)
	}
	return &zoekt.RepoList{
		Repos: []*zoekt.RepoListEntry{
			{
				Repository: zoekt.Repository{
					Name: "test-repo",
					URL:  "https://example.com/test-repo",
				},
			},
		},
	}, nil
}

func (m *mockSearcher) Close() {}

func (m *mockSearcher) String() string {
	return "mockSearcher"
}

func TestMCPServer_Initialize(t *testing.T) {
	server := NewServer(&mockSearcher{})

	req := Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "initialize",
		Params: map[string]interface{}{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]interface{}{},
			"clientInfo": map[string]interface{}{
				"name":    "test-client",
				"version": "1.0.0",
			},
		},
	}

	body, _ := json.Marshal(req)
	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
	recorder := httptest.NewRecorder()

	server.ServeHTTP(recorder, httpReq)

	if recorder.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", recorder.Code)
	}

	var resp Response
	if err := json.NewDecoder(recorder.Body).Decode(&resp); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if resp.Error != nil {
		t.Errorf("Unexpected error: %v", resp.Error)
	}

	if resp.Result == nil {
		t.Fatal("Expected result, got nil")
	}

	// Verify the response contains the expected fields
	result, ok := resp.Result.(map[string]interface{})
	if !ok {
		t.Fatal("Expected result to be a map")
	}

	// Check protocol version
	if result["protocolVersion"] != protocolVersion {
		t.Errorf("Expected protocolVersion %s, got %v", protocolVersion, result["protocolVersion"])
	}

	// Check server info
	serverInfo, ok := result["serverInfo"].(map[string]interface{})
	if !ok {
		t.Fatal("Expected serverInfo to be a map")
	}

	if serverInfo["name"] != serverName {
		t.Errorf("Expected serverInfo.name %s, got %v", serverName, serverInfo["name"])
	}

	if serverInfo["version"] != serverVersion {
		t.Errorf("Expected serverInfo.version %s, got %v", serverVersion, serverInfo["version"])
	}
}

func TestMCPServer_ToolsList(t *testing.T) {
	server := NewServer(&mockSearcher{})

	req := Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/list",
	}

	body, _ := json.Marshal(req)
	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
	recorder := httptest.NewRecorder()

	server.ServeHTTP(recorder, httpReq)

	if recorder.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", recorder.Code)
	}

	var resp Response
	if err := json.NewDecoder(recorder.Body).Decode(&resp); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if resp.Error != nil {
		t.Errorf("Unexpected error: %v", resp.Error)
	}

	result, ok := resp.Result.(map[string]interface{})
	if !ok {
		t.Fatal("Expected result to be a map")
	}

	tools, ok := result["tools"].([]interface{})
	if !ok {
		t.Fatal("Expected tools to be an array")
	}

	expectedTools := map[string]bool{
		"search":            false,
		"list_repositories": false,
		"fetch_content":     false,
		"search_guide":      false,
	}

	for _, tool := range tools {
		toolMap := tool.(map[string]interface{})
		name := toolMap["name"].(string)
		if _, exists := expectedTools[name]; exists {
			expectedTools[name] = true
		}
	}

	for name, found := range expectedTools {
		if !found {
			t.Errorf("Expected tool %s not found", name)
		}
	}
}

func TestMCPServer_ToolCall_SearchGuide(t *testing.T) {
	server := NewServer(&mockSearcher{})

	req := Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
		Params: map[string]interface{}{
			"name": "search_guide",
			"arguments": map[string]interface{}{
				"objective": "find HTTP handlers",
			},
		},
	}

	body, _ := json.Marshal(req)
	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
	recorder := httptest.NewRecorder()

	server.ServeHTTP(recorder, httpReq)

	if recorder.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", recorder.Code)
	}

	var resp Response
	if err := json.NewDecoder(recorder.Body).Decode(&resp); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if resp.Error != nil {
		t.Errorf("Unexpected error: %v", resp.Error)
	}

	if resp.Result == nil {
		t.Fatal("Expected result, got nil")
	}

	// Verify the result contains content
	result, ok := resp.Result.(map[string]interface{})
	if !ok {
		t.Fatal("Expected result to be a map")
	}

	content, ok := result["content"].([]interface{})
	if !ok {
		t.Fatal("Expected result.content to be an array")
	}

	if len(content) == 0 {
		t.Fatal("Expected at least one content item in the guide")
	}

	// Verify the first content item has text
	firstItem, ok := content[0].(map[string]interface{})
	if !ok {
		t.Fatal("Expected content item to be a map")
	}

	text, ok := firstItem["text"].(string)
	if !ok || text == "" {
		t.Error("Expected content item to have non-empty text field")
	}
}

func TestMCPServer_InvalidMethod(t *testing.T) {
	server := NewServer(&mockSearcher{})

	httpReq := httptest.NewRequest("GET", "/mcp", nil)
	recorder := httptest.NewRecorder()

	server.ServeHTTP(recorder, httpReq)

	if recorder.Code != http.StatusMethodNotAllowed {
		t.Errorf("Expected status 405, got %d", recorder.Code)
	}
}

func TestMCPServer_InvalidJSON(t *testing.T) {
	server := NewServer(&mockSearcher{})

	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader([]byte("invalid json")))
	recorder := httptest.NewRecorder()

	server.ServeHTTP(recorder, httpReq)

	if recorder.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", recorder.Code)
	}

	var resp Response
	bodyBytes, _ := io.ReadAll(recorder.Body)
	if err := json.Unmarshal(bodyBytes, &resp); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if resp.Error == nil {
		t.Error("Expected error for invalid JSON")
	}

	if resp.Error.Code != ParseError {
		t.Errorf("Expected ParseError code %d, got %d", ParseError, resp.Error.Code)
	}
}

func TestMCPServer_ToolCall_NonexistentTool(t *testing.T) {
	server := NewServer(&mockSearcher{})

	req := Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
		Params: map[string]interface{}{
			"name":      "nonexistent_tool",
			"arguments": map[string]interface{}{},
		},
	}

	body, _ := json.Marshal(req)
	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
	recorder := httptest.NewRecorder()

	server.ServeHTTP(recorder, httpReq)

	if recorder.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", recorder.Code)
	}

	var resp Response
	if err := json.NewDecoder(recorder.Body).Decode(&resp); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if resp.Error == nil {
		t.Fatal("Expected error for nonexistent tool")
	}

	if resp.Error.Code != InternalError {
		t.Errorf("Expected InternalError code %d, got %d", InternalError, resp.Error.Code)
	}
}

func TestMCPServer_ToolCall_InvalidArgumentType(t *testing.T) {
	server := NewServer(&mockSearcher{})

	req := Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
		Params: map[string]interface{}{
			"name":      123, // Should be a string
			"arguments": map[string]interface{}{},
		},
	}

	body, _ := json.Marshal(req)
	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
	recorder := httptest.NewRecorder()

	server.ServeHTTP(recorder, httpReq)

	if recorder.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", recorder.Code)
	}

	var resp Response
	if err := json.NewDecoder(recorder.Body).Decode(&resp); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if resp.Error == nil {
		t.Fatal("Expected error for invalid argument type")
	}

	if resp.Error.Code != InternalError {
		t.Errorf("Expected InternalError code %d, got %d", InternalError, resp.Error.Code)
	}
}

func TestMCPServer_ToolCall_SearcherError(t *testing.T) {
	expectedErr := errors.New("search backend unavailable")

	searcher := &mockSearcher{
		searchFunc: func(ctx context.Context, q query.Q, opts *zoekt.SearchOptions) (*zoekt.SearchResult, error) {
			return nil, expectedErr
		},
	}

	server := NewServer(searcher)

	req := Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
		Params: map[string]interface{}{
			"name": "search",
			"arguments": map[string]interface{}{
				"query": "test",
			},
		},
	}

	body, _ := json.Marshal(req)
	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
	recorder := httptest.NewRecorder()

	server.ServeHTTP(recorder, httpReq)

	if recorder.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", recorder.Code)
	}

	var resp Response
	if err := json.NewDecoder(recorder.Body).Decode(&resp); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	// The server should return a successful response with an error in the content
	if resp.Error != nil {
		t.Errorf("Expected no JSON-RPC error, got: %v", resp.Error)
	}

	result, ok := resp.Result.(map[string]interface{})
	if !ok {
		t.Fatal("Expected result to be a map")
	}

	isError, _ := result["isError"].(bool)
	if !isError {
		t.Error("Expected isError to be true")
	}

	content, ok := result["content"].([]interface{})
	if !ok || len(content) == 0 {
		t.Fatal("Expected content array with error message")
	}
}
