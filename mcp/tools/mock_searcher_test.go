package tools

import (
	"context"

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
	return &zoekt.SearchResult{}, nil
}

func (m *mockSearcher) List(ctx context.Context, q query.Q, opts *zoekt.ListOptions) (*zoekt.RepoList, error) {
	if m.listFunc != nil {
		return m.listFunc(ctx, q, opts)
	}
	return &zoekt.RepoList{}, nil
}

func (m *mockSearcher) Close() {}

func (m *mockSearcher) String() string {
	return "mockSearcher"
}
