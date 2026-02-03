package tools

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/sourcegraph/zoekt"
	"github.com/sourcegraph/zoekt/query"
)

// TestFetchContentTool_FetchFile tests fetching a file successfully
func TestFetchContentTool_FetchFile(t *testing.T) {
	fileContent := "package main\n\nfunc main() {}\n"
	
	searcher := &mockSearcher{
		searchFunc: func(ctx context.Context, q query.Q, opts *zoekt.SearchOptions) (*zoekt.SearchResult, error) {
			return &zoekt.SearchResult{
				Files: []zoekt.FileMatch{
					{
						FileName:   "cmd/main.go",
						Repository: "test-repo",
						Content:    []byte(fileContent),
						Branches:   []string{"main"},
					},
				},
			}, nil
		},
	}

	tool := NewFetchContentTool(searcher)
	args := map[string]interface{}{
		"repository": "test-repo",
		"path":       "cmd/main.go",
	}

	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	if len(result.Content) != 1 {
		t.Fatalf("Expected 1 content item, got %d", len(result.Content))
	}

	var response struct {
		Type    string `json:"type"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(result.Content[0].Text), &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if response.Type != "file" {
		t.Errorf("Expected type 'file', got '%s'", response.Type)
	}

	if response.Content != fileContent {
		t.Errorf("Expected content %q, got %q", fileContent, response.Content)
	}
}

// TestFetchContentTool_ListDirectory tests listing directory contents
func TestFetchContentTool_ListDirectory(t *testing.T) {
	searcher := &mockSearcher{
		searchFunc: func(ctx context.Context, q query.Q, opts *zoekt.SearchOptions) (*zoekt.SearchResult, error) {
			return &zoekt.SearchResult{
				Files: []zoekt.FileMatch{
					{
						FileName:   "cmd/main.go",
						Repository: "test-repo",
						Branches:   []string{"main"},
					},
					{
						FileName:   "cmd/server.go",
						Repository: "test-repo",
						Branches:   []string{"main"},
					},
					{
						FileName:   "cmd/utils/helper.go",
						Repository: "test-repo",
						Branches:   []string{"main"},
					},
				},
			}, nil
		},
	}

	tool := NewFetchContentTool(searcher)
	args := map[string]interface{}{
		"repository": "test-repo",
		"path":       "cmd",
	}

	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	var response struct {
		Type    string `json:"type"`
		Entries []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"entries"`
	}
	if err := json.Unmarshal([]byte(result.Content[0].Text), &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if response.Type != "directory" {
		t.Errorf("Expected type 'directory', got '%s'", response.Type)
	}

	if len(response.Entries) != 3 {
		t.Errorf("Expected 3 entries, got %d", len(response.Entries))
	}
}

// TestFetchContentTool_FileNotFound tests when file doesn't exist
func TestFetchContentTool_FileNotFound(t *testing.T) {
	searcher := &mockSearcher{
		searchFunc: func(ctx context.Context, q query.Q, opts *zoekt.SearchOptions) (*zoekt.SearchResult, error) {
			return &zoekt.SearchResult{Files: []zoekt.FileMatch{}}, nil
		},
	}

	tool := NewFetchContentTool(searcher)
	args := map[string]interface{}{
		"repository": "test-repo",
		"path":       "nonexistent.go",
	}

	_, err := tool.Execute(context.Background(), args)
	if err == nil {
		t.Fatal("Expected error for nonexistent file, got nil")
	}
}

// TestFetchContentTool_BranchFiltering tests branch parameter filtering
func TestFetchContentTool_BranchFiltering(t *testing.T) {
	fileContent := "content from feature branch"
	
	searcher := &mockSearcher{
		searchFunc: func(ctx context.Context, q query.Q, opts *zoekt.SearchOptions) (*zoekt.SearchResult, error) {
			return &zoekt.SearchResult{
				Files: []zoekt.FileMatch{
					{
						FileName:   "test.go",
						Repository: "test-repo",
						Content:    []byte(fileContent),
						Branches:   []string{"feature-branch"},
					},
				},
			}, nil
		},
	}

	tool := NewFetchContentTool(searcher)
	args := map[string]interface{}{
		"repository": "test-repo",
		"path":       "test.go",
		"branch":     "feature-branch",
	}

	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	var response struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(result.Content[0].Text), &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if response.Content != fileContent {
		t.Errorf("Expected content from feature branch")
	}
}

// TestFetchContentTool_MissingRequiredParams tests missing required parameters
func TestFetchContentTool_MissingRequiredParams(t *testing.T) {
	tool := NewFetchContentTool(&mockSearcher{})

	tests := []struct {
		name string
		args map[string]interface{}
	}{
		{"missing repository", map[string]interface{}{"path": "test.go"}},
		{"empty repository", map[string]interface{}{"repository": "", "path": "test.go"}},
		{"missing path", map[string]interface{}{"repository": "test-repo"}},
		{"empty path", map[string]interface{}{"repository": "test-repo", "path": ""}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tool.Execute(context.Background(), tt.args)
			if err == nil {
				t.Fatal("Expected error, got nil")
			}
		})
	}
}

// TestFetchContentTool_SearcherError tests error handling when searcher fails
func TestFetchContentTool_SearcherError(t *testing.T) {
	expectedErr := errors.New("search backend unavailable")
	callCount := 0

	searcher := &mockSearcher{
		searchFunc: func(ctx context.Context, q query.Q, opts *zoekt.SearchOptions) (*zoekt.SearchResult, error) {
			callCount++
			return nil, expectedErr
		},
	}

	tool := NewFetchContentTool(searcher)
	args := map[string]interface{}{
		"repository": "test-repo",
		"path":       "test.go",
	}

	_, err := tool.Execute(context.Background(), args)
	if err == nil {
		t.Fatal("Expected error when searcher fails, got nil")
	}

	// Verify that the searcher was only called once (for fetchFile)
	// and that it didn't proceed to listDirectory after the first failure
	if callCount != 1 {
		t.Errorf("Expected searcher to be called exactly once, but was called %d times", callCount)
	}

	// Verify that the error message indicates it's a fetch error, not a directory listing error
	if !errors.Is(err, expectedErr) && err.Error() != "failed to fetch file: search failed: "+expectedErr.Error() {
		t.Errorf("Expected error to be about fetch failure, got: %v", err)
	}
}
