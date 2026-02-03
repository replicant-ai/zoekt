package tools

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/sourcegraph/zoekt"
	"github.com/sourcegraph/zoekt/query"
)

// TestSearchTool_BasicQuery tests basic search with default parameters
func TestSearchTool_BasicQuery(t *testing.T) {
	searcher := &mockSearcher{
		searchFunc: func(ctx context.Context, q query.Q, opts *zoekt.SearchOptions) (*zoekt.SearchResult, error) {
			return &zoekt.SearchResult{
				Stats: zoekt.Stats{
					Duration:        50 * time.Millisecond,
					FileCount:       2,
					MatchCount:      3,
					FilesConsidered: 10,
					FilesSkipped:    0,
				},
				Files: []zoekt.FileMatch{
					{
						FileName:   "main.go",
						Repository: "test-repo",
						Language:   "Go",
						Branches:   []string{"main"},
						LineMatches: []zoekt.LineMatch{
							{
								LineNumber: 10,
								Line:       []byte("func main() {"),
								LineFragments: []zoekt.LineFragmentMatch{
									{
										LineOffset:  5,
										MatchLength: 4,
									},
								},
							},
						},
					},
				},
			}, nil
		},
	}

	tool := NewSearchTool(searcher)
	args := map[string]interface{}{
		"query": "func",
	}

	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	if len(result.Content) != 1 {
		t.Fatalf("Expected 1 content item, got %d", len(result.Content))
	}

	// Parse the JSON response
	var response struct {
		Files []struct {
			Filename string `json:"filename"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(result.Content[0].Text), &response); err != nil {
		t.Fatalf("Failed to parse response JSON: %v", err)
	}

	if len(response.Files) != 1 {
		t.Errorf("Expected 1 file, got %d", len(response.Files))
	}
}

// TestSearchTool_InvalidQuery tests with invalid query syntax
func TestSearchTool_InvalidQuery(t *testing.T) {
	searcher := &mockSearcher{}
	tool := NewSearchTool(searcher)

	args := map[string]interface{}{
		"query": "func[",
	}

	_, err := tool.Execute(context.Background(), args)
	if err == nil {
		t.Error("Expected error for invalid query, got nil")
	}
}

// TestSearchTool_MissingRequiredParams tests missing query parameter
func TestSearchTool_MissingRequiredParams(t *testing.T) {
	searcher := &mockSearcher{}
	tool := NewSearchTool(searcher)

	tests := []struct {
		name string
		args map[string]interface{}
	}{
		{"missing query", map[string]interface{}{}},
		{"empty query", map[string]interface{}{"query": ""}},
		{"query wrong type", map[string]interface{}{"query": 123}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tool.Execute(context.Background(), tt.args)
			if err == nil {
				t.Error("Expected error for invalid args, got nil")
			}
		})
	}
}

// TestSearchTool_EmptyResults tests when search returns no results
func TestSearchTool_EmptyResults(t *testing.T) {
	searcher := &mockSearcher{
		searchFunc: func(ctx context.Context, q query.Q, opts *zoekt.SearchOptions) (*zoekt.SearchResult, error) {
			return &zoekt.SearchResult{
				Stats: zoekt.Stats{
					Duration:        10 * time.Millisecond,
					FileCount:       0,
					MatchCount:      0,
					FilesConsidered: 100,
				},
				Files: []zoekt.FileMatch{},
			}, nil
		},
	}

	tool := NewSearchTool(searcher)
	args := map[string]interface{}{
		"query": "nonexistent",
	}

	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	var response struct {
		Files []interface{} `json:"files"`
	}
	if err := json.Unmarshal([]byte(result.Content[0].Text), &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if len(response.Files) != 0 {
		t.Errorf("Expected 0 files, got %d", len(response.Files))
	}
}

// TestSearchTool_Pagination tests the num parameter
func TestSearchTool_Pagination(t *testing.T) {
	tests := []struct {
		name            string
		numParam        interface{}
		expectedMaxMatch int
	}{
		{"default", nil, 100},        // Default value
		{"custom 50", float64(50), 50},
		{"large 5000", float64(5000), 5000},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var capturedMaxMatch int
			searcher := &mockSearcher{
				searchFunc: func(ctx context.Context, q query.Q, opts *zoekt.SearchOptions) (*zoekt.SearchResult, error) {
					capturedMaxMatch = opts.TotalMaxMatchCount
					return &zoekt.SearchResult{Files: []zoekt.FileMatch{}}, nil
				},
			}

			tool := NewSearchTool(searcher)
			args := map[string]interface{}{"query": "test"}
			if tt.numParam != nil {
				args["num"] = tt.numParam
			}

			_, err := tool.Execute(context.Background(), args)
			if err != nil {
				t.Errorf("Execute failed: %v", err)
			}

			// Verify that TotalMaxMatchCount was set correctly
			if capturedMaxMatch != tt.expectedMaxMatch {
				t.Errorf("Expected TotalMaxMatchCount=%d, got %d", tt.expectedMaxMatch, capturedMaxMatch)
			}
		})
	}
}

// TestSearchTool_WholeFileContent tests whole=true parameter
func TestSearchTool_WholeFileContent(t *testing.T) {
	fileContent := "package main\n\nfunc main() {}"

	searcher := &mockSearcher{
		searchFunc: func(ctx context.Context, q query.Q, opts *zoekt.SearchOptions) (*zoekt.SearchResult, error) {
			if !opts.Whole {
				t.Error("Expected Whole=true")
			}

			return &zoekt.SearchResult{
				Files: []zoekt.FileMatch{
					{
						FileName:   "main.go",
						Repository: "test-repo",
						Content:    []byte(fileContent),
					},
				},
			}, nil
		},
	}

	tool := NewSearchTool(searcher)
	args := map[string]interface{}{
		"query": "main",
		"whole": true,
	}

	_, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
}

// TestSearchTool_ContextLines tests context_lines parameter
func TestSearchTool_ContextLines(t *testing.T) {
	searcher := &mockSearcher{
		searchFunc: func(ctx context.Context, q query.Q, opts *zoekt.SearchOptions) (*zoekt.SearchResult, error) {
			if opts.NumContextLines != 2 {
				t.Errorf("Expected NumContextLines=2, got %d", opts.NumContextLines)
			}
			return &zoekt.SearchResult{Files: []zoekt.FileMatch{}}, nil
		},
	}

	tool := NewSearchTool(searcher)
	args := map[string]interface{}{
		"query":         "test",
		"context_lines": float64(2),
	}

	_, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
}
