package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/grafana/regexp"
	"github.com/sourcegraph/zoekt"
	"github.com/sourcegraph/zoekt/query"
)

// FetchContentTool implements the fetch_content tool
type FetchContentTool struct {
	searcher zoekt.Searcher
}

// NewFetchContentTool creates a new fetch_content tool
func NewFetchContentTool(searcher zoekt.Searcher) *FetchContentTool {
	return &FetchContentTool{searcher: searcher}
}

// Name returns the tool name
func (t *FetchContentTool) Name() string {
	return "fetch_content"
}

// Description returns the tool description
func (t *FetchContentTool) Description() string {
	return "Retrieve file content or directory listing from indexed repositories. Supports fetching specific files or browsing directory contents."
}

// InputSchema returns the JSON schema for the tool's input
func (t *FetchContentTool) InputSchema() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"repository": map[string]interface{}{
				"type":        "string",
				"description": "Repository name (required)",
			},
			"path": map[string]interface{}{
				"type":        "string",
				"description": "File or directory path (required)",
			},
			"branch": map[string]interface{}{
				"type":        "string",
				"description": "Branch name (optional, uses first branch if not specified)",
			},
		},
		"required": []string{"repository", "path"},
	}
}

// Execute executes the fetch_content tool
func (t *FetchContentTool) Execute(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
	// Parse arguments
	repository, ok := args["repository"].(string)
	if !ok || repository == "" {
		return nil, fmt.Errorf("repository parameter is required and must be a string")
	}

	filePath, ok := args["path"].(string)
	if !ok || filePath == "" {
		return nil, fmt.Errorf("path parameter is required and must be a string")
	}

	branch, _ := args["branch"].(string)

	// Try to fetch as a file first
	content, fileErr := t.fetchFile(ctx, repository, filePath, branch)
	if fileErr == nil {
		response := fetchFileResponse{
			Type:    "file",
			Content: content,
		}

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

	// If not a file (file not found), try to list as directory
	// Only proceed if the error is specifically "file not found", not a real searcher error
	if fileErr.Error() != "file not found" {
		return nil, fmt.Errorf("failed to fetch file: %w", fileErr)
	}

	entries, err := t.listDirectory(ctx, repository, filePath, branch)
	if err != nil {
		return nil, fmt.Errorf("path not found or not accessible: %w", err)
	}

	response := fetchDirectoryResponse{
		Type:    "directory",
		Entries: entries,
	}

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

// fetchFile attempts to fetch a specific file
func (t *FetchContentTool) fetchFile(ctx context.Context, repository, filePath, branch string) (string, error) {
	// Build query: match exact file in exact repo
	// Example query: "repo:^myrepo$ file:^path/to/file.go$"
	repoQuery := &query.Repo{
		Regexp: regexp.MustCompile("^" + regexp.QuoteMeta(repository) + "$"),
	}

	fileQuery := &query.Substring{
		Pattern:       filePath,
		FileName:      true,
		CaseSensitive: true,
	}

	q := &query.And{
		Children: []query.Q{repoQuery, fileQuery},
	}

	// Execute search with whole file content
	opts := &zoekt.SearchOptions{
		Whole:              true,
		TotalMaxMatchCount: 1,
	}

	result, err := t.searcher.Search(ctx, q, opts)
	if err != nil {
		return "", fmt.Errorf("search failed: %w", err)
	}

	// Look for exact file match
	for _, file := range result.Files {
		if file.Repository == repository && file.FileName == filePath {
			// Filter by branch if specified
			if branch != "" {
				found := false
				for _, b := range file.Branches {
					if b == branch {
						found = true
						break
					}
				}
				if !found {
					continue
				}
			}

			return string(file.Content), nil
		}
	}

	return "", fmt.Errorf("file not found")
}

// listDirectory attempts to list files in a directory
func (t *FetchContentTool) listDirectory(ctx context.Context, repository, dirPath, branch string) ([]directoryEntry, error) {
	// Normalize directory path
	dirPath = strings.TrimSuffix(dirPath, "/")
	if dirPath == "" {
		dirPath = "."
	}

	// Build query to find files in this directory
	// We search for files that start with the directory path
	repoQuery := &query.Repo{
		Regexp: regexp.MustCompile("^" + regexp.QuoteMeta(repository) + "$"),
	}

	q := repoQuery

	// Execute search
	opts := &zoekt.SearchOptions{
		TotalMaxMatchCount: 1000,
	}

	result, err := t.searcher.Search(ctx, q, opts)
	if err != nil {
		return nil, fmt.Errorf("search failed: %w", err)
	}

	// Collect unique entries at this directory level
	entriesMap := make(map[string]bool)
	var entries []directoryEntry

	for _, file := range result.Files {
		if file.Repository != repository {
			continue
		}

		// Filter by branch if specified
		if branch != "" {
			found := false
			for _, b := range file.Branches {
				if b == branch {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}

		// Check if file is in this directory
		var relativePath string
		if dirPath == "." {
			relativePath = file.FileName
		} else if strings.HasPrefix(file.FileName, dirPath+"/") {
			relativePath = strings.TrimPrefix(file.FileName, dirPath+"/")
		} else {
			continue
		}

		// Get the first component (immediate child)
		parts := strings.SplitN(relativePath, "/", 2)
		if len(parts) == 0 {
			continue
		}

		name := parts[0]
		isDir := len(parts) > 1

		// Add to entries if not already present
		key := name
		if isDir {
			key = name + "/"
		}

		if !entriesMap[key] {
			entriesMap[key] = true
			entryType := "file"
			if isDir {
				entryType = "directory"
			}
			entries = append(entries, directoryEntry{
				Name: name,
				Type: entryType,
			})
		}
	}

	if len(entries) == 0 {
		return nil, fmt.Errorf("directory not found or empty")
	}

	return entries, nil
}

// fetchFileResponse represents the response for a file fetch
type fetchFileResponse struct {
	Type    string `json:"type"`
	Content string `json:"content"`
}

// fetchDirectoryResponse represents the response for a directory listing
type fetchDirectoryResponse struct {
	Type    string           `json:"type"`
	Entries []directoryEntry `json:"entries"`
}

type directoryEntry struct {
	Name string `json:"name"`
	Type string `json:"type"`
}
