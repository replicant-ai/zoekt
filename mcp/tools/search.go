package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sourcegraph/zoekt"
	"github.com/sourcegraph/zoekt/query"
)

// SearchTool implements the search tool
type SearchTool struct {
	searcher zoekt.Searcher
}

// NewSearchTool creates a new search tool
func NewSearchTool(searcher zoekt.Searcher) *SearchTool {
	return &SearchTool{searcher: searcher}
}

// Name returns the tool name
func (t *SearchTool) Name() string {
	return "search"
}

// Description returns the tool description
func (t *SearchTool) Description() string {
	return `Search across indexed codebases using Zoekt's query syntax. Supports regex patterns, file filters, language filters, and more.

CRITICAL: ALWAYS check stats.files_skipped in the response. If > 0, you MUST immediately retry with a higher 'num' value to get ALL results. Missing truncated results will cause you to miss important files.

BEST PRACTICES:
(1) Start with num=100, scale up if truncated: 100 → 500 → 5000 → 10000
(2) Always check stats.files_skipped to know if you're seeing all results
(3) Refine queries with file filters (file:\.go$) or language filters (lang:python) instead of just increasing num`
}

// InputSchema returns the JSON schema for the tool's input
func (t *SearchTool) InputSchema() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"query": map[string]interface{}{
				"type":        "string",
				"description": "Zoekt query string (supports regex, file:pattern, lang:language, etc.)",
			},
			"num": map[string]interface{}{
				"type":        "integer",
				"description": "Maximum number of file results to return (default: 100). Always check stats.files_skipped to ensure you've retrieved all results.",
				"default":     100,
			},
			"whole": map[string]interface{}{
				"type":        "boolean",
				"description": "Return whole file content instead of just matches (default: false)",
				"default":     false,
			},
			"context_lines": map[string]interface{}{
				"type":        "integer",
				"description": "Number of context lines before and after each match (default: 0)",
				"default":     0,
			},
		},
		"required": []string{"query"},
	}
}

// Execute executes the search tool
func (t *SearchTool) Execute(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
	// Parse arguments
	queryStr, ok := args["query"].(string)
	if !ok || queryStr == "" {
		return nil, fmt.Errorf("query parameter is required and must be a string")
	}

	num := 100 // Default to 100 for manageable initial results
	if n, ok := args["num"].(float64); ok {
		num = int(n)
	}

	whole := false
	if w, ok := args["whole"].(bool); ok {
		whole = w
	}

	contextLines := 0
	if cl, ok := args["context_lines"].(float64); ok {
		contextLines = int(cl)
	}

	// Parse query
	q, err := query.Parse(queryStr)
	if err != nil {
		return nil, fmt.Errorf("failed to parse query: %w", err)
	}

	// Execute search
	opts := &zoekt.SearchOptions{
		Whole:            whole,
		TotalMaxMatchCount: num,
		NumContextLines:  contextLines,
	}

	result, err := t.searcher.Search(ctx, q, opts)
	if err != nil {
		return nil, fmt.Errorf("search failed: %w", err)
	}

	// Format results
	response := formatSearchResult(result, whole)

	// Convert to JSON
	jsonBytes, err := json.MarshalIndent(response, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to format results: %w", err)
	}

	return &ToolCallResult{
		Content: []ContentItem{
			{
				Type: "text",
				Text: string(jsonBytes),
			},
		},
	}, nil
}

// searchResponse represents the formatted search response
type searchResponse struct {
	Files []fileResult       `json:"files"`
	Stats searchStats        `json:"stats"`
}

type fileResult struct {
	Repository string         `json:"repository"`
	Filename   string         `json:"filename"`
	Branches   []string       `json:"branches,omitempty"`
	Language   string         `json:"language,omitempty"`
	Matches    []matchResult  `json:"matches,omitempty"`
	Content    string         `json:"content,omitempty"`
}

type matchResult struct {
	LineNumber int              `json:"line_number"`
	Line       string           `json:"line"`
	Fragments  []fragmentResult `json:"fragments,omitempty"`
}

type fragmentResult struct {
	Offset int    `json:"offset"`
	Length int    `json:"length"`
	Match  string `json:"match"`
}

type searchStats struct {
	DurationMs       int64  `json:"duration_ms"`
	FileCount        int    `json:"file_count"`
	MatchCount       int    `json:"match_count"`
	FilesConsidered  int    `json:"files_considered"`
	FilesSkipped     int    `json:"files_skipped"`
	ResultsTruncated bool   `json:"results_truncated"`
	TruncationNote   string `json:"truncation_note,omitempty"`
}

// formatSearchResult converts zoekt.SearchResult to our response format
func formatSearchResult(result *zoekt.SearchResult, includeContent bool) searchResponse {
	files := make([]fileResult, 0, len(result.Files))

	for _, file := range result.Files {
		fr := fileResult{
			Repository: file.Repository,
			Filename:   file.FileName,
			Branches:   file.Branches,
			Language:   file.Language,
		}

		// Add matches
		if len(file.LineMatches) > 0 {
			fr.Matches = make([]matchResult, 0, len(file.LineMatches))
			for _, lm := range file.LineMatches {
				mr := matchResult{
					LineNumber: lm.LineNumber,
					Line:       string(lm.Line),
				}

				// Add fragments
				if len(lm.LineFragments) > 0 {
					mr.Fragments = make([]fragmentResult, 0, len(lm.LineFragments))
					for _, frag := range lm.LineFragments {
						// Extract the matched text
						lineBytes := lm.Line
						start := frag.LineOffset
						end := start + frag.MatchLength
						if start >= 0 && end <= len(lineBytes) {
							mr.Fragments = append(mr.Fragments, fragmentResult{
								Offset: frag.LineOffset,
								Length: frag.MatchLength,
								Match:  string(lineBytes[start:end]),
							})
						}
					}
				}

				fr.Matches = append(fr.Matches, mr)
			}
		}

		// Add content if requested
		if includeContent && len(file.Content) > 0 {
			fr.Content = string(file.Content)
		}

		files = append(files, fr)
	}

	stats := searchStats{
		DurationMs:       result.Duration.Milliseconds(),
		FileCount:        result.FileCount,
		MatchCount:       result.MatchCount,
		FilesConsidered:  result.FilesConsidered,
		FilesSkipped:     result.FilesSkipped,
		ResultsTruncated: result.FilesSkipped > 0,
	}

	if result.FilesSkipped > 0 {
		stats.TruncationNote = fmt.Sprintf("WARNING: %d files were skipped due to result limit. Increase the 'num' parameter or refine your query to see all results.", result.FilesSkipped)
	}

	return searchResponse{
		Files: files,
		Stats: stats,
	}
}
