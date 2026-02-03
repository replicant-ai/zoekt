package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/sourcegraph/zoekt"
	"github.com/sourcegraph/zoekt/query"
)

// TestListRepositoriesTool_BasicListing tests basic repository listing
func TestListRepositoriesTool_BasicListing(t *testing.T) {
	searcher := &mockSearcher{
		listFunc: func(ctx context.Context, q query.Q, opts *zoekt.ListOptions) (*zoekt.RepoList, error) {
			return &zoekt.RepoList{
				Repos: []*zoekt.RepoListEntry{
					{
						Repository: zoekt.Repository{
							Name: "repo1",
							Branches: []zoekt.RepositoryBranch{
								{Name: "main", Version: "abc123"},
							},
						},
					},
					{
						Repository: zoekt.Repository{
							Name: "repo2",
							Branches: []zoekt.RepositoryBranch{
								{Name: "master", Version: "def456"},
							},
						},
					},
				},
			}, nil
		},
	}

	tool := NewListRepositoriesTool(searcher)
	input := map[string]interface{}{}
	result, err := tool.Execute(context.Background(), input)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	var listResult struct {
		Repositories []struct {
			Name string `json:"name"`
		} `json:"repositories"`
	}
	if err := json.Unmarshal([]byte(result.Content[0].Text), &listResult); err != nil {
		t.Fatalf("Failed to parse result: %v", err)
	}

	if len(listResult.Repositories) != 2 {
		t.Errorf("Expected 2 repositories, got %d", len(listResult.Repositories))
	}
}

// TestListRepositoriesTool_NamePattern tests name pattern filtering
func TestListRepositoriesTool_NamePattern(t *testing.T) {
	searcher := &mockSearcher{
		listFunc: func(ctx context.Context, q query.Q, opts *zoekt.ListOptions) (*zoekt.RepoList, error) {
			return &zoekt.RepoList{
				Repos: []*zoekt.RepoListEntry{
					{
						Repository: zoekt.Repository{
							Name: "github.com/sourcegraph/zoekt",
						},
					},
				},
			}, nil
		},
	}

	tool := NewListRepositoriesTool(searcher)
	input := map[string]interface{}{
		"name_pattern": "sourcegraph",
	}
	result, err := tool.Execute(context.Background(), input)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	var listResult struct {
		Repositories []struct {
			Name string `json:"name"`
		} `json:"repositories"`
	}
	if err := json.Unmarshal([]byte(result.Content[0].Text), &listResult); err != nil {
		t.Fatalf("Failed to parse result: %v", err)
	}

	if len(listResult.Repositories) != 1 {
		t.Errorf("Expected 1 repository, got %d", len(listResult.Repositories))
	}
}

// TestListRepositoriesTool_MaxResults tests result limiting
func TestListRepositoriesTool_MaxResults(t *testing.T) {
	allRepos := []*zoekt.RepoListEntry{
		{Repository: zoekt.Repository{Name: "repo1"}},
		{Repository: zoekt.Repository{Name: "repo2"}},
		{Repository: zoekt.Repository{Name: "repo3"}},
		{Repository: zoekt.Repository{Name: "repo4"}},
		{Repository: zoekt.Repository{Name: "repo5"}},
	}

	searcher := &mockSearcher{
		listFunc: func(ctx context.Context, q query.Q, opts *zoekt.ListOptions) (*zoekt.RepoList, error) {
			return &zoekt.RepoList{Repos: allRepos}, nil
		},
	}

	tool := NewListRepositoriesTool(searcher)
	input := map[string]interface{}{
		"max_results": float64(3),
	}
	result, err := tool.Execute(context.Background(), input)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	var listResult struct {
		Repositories []struct {
			Name string `json:"name"`
		} `json:"repositories"`
	}
	if err := json.Unmarshal([]byte(result.Content[0].Text), &listResult); err != nil {
		t.Fatalf("Failed to parse result: %v", err)
	}

	if len(listResult.Repositories) != 3 {
		t.Errorf("Expected exactly 3 repositories, got %d", len(listResult.Repositories))
	}
}

// TestListRepositoriesTool_InvalidRegex tests invalid regex pattern handling
func TestListRepositoriesTool_InvalidRegex(t *testing.T) {
	searcher := &mockSearcher{
		listFunc: func(ctx context.Context, q query.Q, opts *zoekt.ListOptions) (*zoekt.RepoList, error) {
			return &zoekt.RepoList{Repos: []*zoekt.RepoListEntry{}}, nil
		},
	}

	tool := NewListRepositoriesTool(searcher)
	input := map[string]interface{}{
		"name_pattern": "[invalid",
	}
	_, err := tool.Execute(context.Background(), input)
	if err == nil {
		t.Error("Expected error for invalid regex, got nil")
	}
}

// TestListRepositoriesTool_EmptyResults tests empty result handling
func TestListRepositoriesTool_EmptyResults(t *testing.T) {
	searcher := &mockSearcher{
		listFunc: func(ctx context.Context, q query.Q, opts *zoekt.ListOptions) (*zoekt.RepoList, error) {
			return &zoekt.RepoList{Repos: []*zoekt.RepoListEntry{}}, nil
		},
	}

	tool := NewListRepositoriesTool(searcher)
	input := map[string]interface{}{
		"name_pattern": "nonexistent",
	}
	result, err := tool.Execute(context.Background(), input)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	var listResult struct {
		Repositories []interface{} `json:"repositories"`
	}
	if err := json.Unmarshal([]byte(result.Content[0].Text), &listResult); err != nil {
		t.Fatalf("Failed to parse result: %v", err)
	}

	if len(listResult.Repositories) != 0 {
		t.Errorf("Expected 0 repositories, got %d", len(listResult.Repositories))
	}
}
