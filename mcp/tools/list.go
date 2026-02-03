package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/grafana/regexp"
	"github.com/sourcegraph/zoekt"
	"github.com/sourcegraph/zoekt/query"
)

// ListRepositoriesTool implements the list_repositories tool
type ListRepositoriesTool struct {
	searcher zoekt.Searcher
}

// NewListRepositoriesTool creates a new list_repositories tool
func NewListRepositoriesTool(searcher zoekt.Searcher) *ListRepositoriesTool {
	return &ListRepositoriesTool{searcher: searcher}
}

// Name returns the tool name
func (t *ListRepositoriesTool) Name() string {
	return "list_repositories"
}

// Description returns the tool description
func (t *ListRepositoriesTool) Description() string {
	return "List indexed repositories with optional filtering by name pattern. Returns repository metadata including branches, stats, and URLs."
}

// InputSchema returns the JSON schema for the tool's input
func (t *ListRepositoriesTool) InputSchema() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"name_pattern": map[string]interface{}{
				"type":        "string",
				"description": "Regex pattern to filter repository names (optional, matches all if not provided)",
			},
			"max_results": map[string]interface{}{
				"type":        "integer",
				"description": "Maximum number of repositories to return (default: 100)",
				"default":     100,
			},
		},
	}
}

// Execute executes the list_repositories tool
func (t *ListRepositoriesTool) Execute(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
	// Parse arguments
	namePattern := ".*" // Match all by default
	if pattern, ok := args["name_pattern"].(string); ok && pattern != "" {
		namePattern = pattern
	}

	maxResults := 100
	if mr, ok := args["max_results"].(float64); ok {
		maxResults = int(mr)
	}

	// Create regex
	re, err := regexp.Compile(namePattern)
	if err != nil {
		return nil, fmt.Errorf("invalid name_pattern regex: %w", err)
	}

	// Create query for repo listing
	q := &query.Repo{Regexp: re}

	// Execute list
	opts := &zoekt.ListOptions{
		Field: zoekt.RepoListFieldRepos,
	}

	result, err := t.searcher.List(ctx, q, opts)
	if err != nil {
		return nil, fmt.Errorf("list failed: %w", err)
	}

	// Format results with limit
	response := formatRepoListResult(result, maxResults)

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

// repoListResponse represents the formatted repository list response
type repoListResponse struct {
	Repositories []repositoryInfo `json:"repositories"`
	TotalCount   int              `json:"total_count"`
}

type repositoryInfo struct {
	Name     string          `json:"name"`
	URL      string          `json:"url,omitempty"`
	Branches []branchInfo    `json:"branches"`
	Stats    repositoryStats `json:"stats"`
}

type branchInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type repositoryStats struct {
	Files        int   `json:"files"`
	ContentBytes int64 `json:"content_bytes"`
	IndexBytes   int64 `json:"index_bytes"`
}

// formatRepoListResult converts zoekt.RepoList to our response format
func formatRepoListResult(result *zoekt.RepoList, maxResults int) repoListResponse {
	repos := make([]repositoryInfo, 0, len(result.Repos))

	count := 0
	for _, entry := range result.Repos {
		if count >= maxResults {
			break
		}

		ri := repositoryInfo{
			Name: entry.Repository.Name,
			URL:  entry.Repository.URL,
		}

		// Add branches
		ri.Branches = make([]branchInfo, 0, len(entry.Repository.Branches))
		for _, branch := range entry.Repository.Branches {
			ri.Branches = append(ri.Branches, branchInfo{
				Name:    branch.Name,
				Version: branch.Version,
			})
		}

		// Add stats
		ri.Stats = repositoryStats{
			Files:        entry.Stats.Documents,
			ContentBytes: entry.Stats.ContentBytes,
			IndexBytes:   entry.Stats.IndexBytes,
		}

		repos = append(repos, ri)
		count++
	}

	return repoListResponse{
		Repositories: repos,
		TotalCount:   len(result.Repos),
	}
}
