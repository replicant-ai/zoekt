package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// SearchGuideTool implements the search_guide tool
type SearchGuideTool struct{}

// NewSearchGuideTool creates a new search_guide tool
func NewSearchGuideTool() *SearchGuideTool {
	return &SearchGuideTool{}
}

// Name returns the tool name
func (t *SearchGuideTool) Name() string {
	return "search_guide"
}

// Description returns the tool description
func (t *SearchGuideTool) Description() string {
	return "Generate context-aware guidance for constructing Zoekt search queries. Provides syntax reference and examples based on your search objective."
}

// InputSchema returns the JSON schema for the tool's input
func (t *SearchGuideTool) InputSchema() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"objective": map[string]interface{}{
				"type":        "string",
				"description": "What you want to find (e.g., 'functions that handle HTTP requests', 'configuration files')",
			},
			"repository_hint": map[string]interface{}{
				"type":        "string",
				"description": "Specific repository context (optional)",
			},
		},
		"required": []string{"objective"},
	}
}

// Execute executes the search_guide tool
func (t *SearchGuideTool) Execute(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
	objective, ok := args["objective"].(string)
	if !ok || objective == "" {
		return nil, fmt.Errorf("objective parameter is required and must be a string")
	}

	repositoryHint, _ := args["repository_hint"].(string)

	guide := generateGuide(objective, repositoryHint)

	jsonBytes, err := json.MarshalIndent(guide, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to format guide: %w", err)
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

// guideResponse represents the search guide response
type guideResponse struct {
	Guide    string          `json:"guide"`
	Examples []guideExample  `json:"examples"`
}

type guideExample struct {
	Description string `json:"description"`
	Query       string `json:"query"`
}

// generateGuide creates a guide based on the objective
func generateGuide(objective, repositoryHint string) guideResponse {
	// Base guide with Zoekt query syntax
	guideText := buildBaseGuide()

	// Generate examples based on objective
	examples := generateExamples(objective, repositoryHint)

	return guideResponse{
		Guide:    guideText,
		Examples: examples,
	}
}

// buildBaseGuide creates the base query syntax guide
func buildBaseGuide() string {
	return "# Zoekt Query Syntax Guide\n\n" +
		"## Basic Search\n" +
		"- **Plain text**: Match literal strings (case-insensitive by default)\n" +
		"  - Example: `TODO` finds all occurrences of \"TODO\"\n\n" +
		"## Regular Expressions\n" +
		"- **Regex patterns**: Use standard regex syntax\n" +
		"  - Example: `func.*Handler` finds functions matching the pattern\n" +
		"  - Example: `(import|require).*http` finds import statements\n\n" +
		"## Field Filters\n\n" +
		"### Repository Filter\n" +
		"- **repo:PATTERN**: Filter by repository name (supports regex)\n" +
		"  - Example: `repo:myproject` searches only in \"myproject\"\n" +
		"  - Example: `repo:^github\\.com/` searches GitHub repositories\n\n" +
		"### File Filter\n" +
		"- **file:PATTERN**: Filter by file path/name (supports regex)\n" +
		"  - Example: `file:\\.go$` searches only Go files\n" +
		"  - Example: `file:src/.*\\.ts$` searches TypeScript files in src/\n" +
		"  - Example: `file:config` finds files with \"config\" in the path\n\n" +
		"### Language Filter\n" +
		"- **lang:LANGUAGE**: Filter by programming language\n" +
		"  - Example: `lang:python` searches only Python files\n" +
		"  - Example: `lang:javascript` searches only JavaScript files\n\n" +
		"### Case Sensitivity\n" +
		"- **case:yes** or **case:no**: Control case sensitivity\n" +
		"  - Example: `case:yes TODO` finds only \"TODO\" (case-sensitive)\n\n" +
		"### Content Filter\n" +
		"- **content:PATTERN**: Search only in file content (not filenames)\n" +
		"  - Example: `content:password` searches file contents\n\n" +
		"## Boolean Operators\n" +
		"- **AND**: Both terms must match (implicit)\n" +
		"  - Example: `import AND database` or just `import database`\n" +
		"- **OR**: Either term must match\n" +
		"  - Example: `TODO OR FIXME`\n" +
		"- **NOT** or **-**: Exclude matches\n" +
		"  - Example: `import -test` finds imports but excludes test files\n\n" +
		"## Combining Filters\n" +
		"Combine multiple filters for precise searches:\n" +
		"- `repo:backend lang:go func.*Handler`\n" +
		"- `file:\\.test\\.js$ -node_modules`\n" +
		"- `lang:python (class|def).*Model`\n\n" +
		"## Special Characters\n" +
		"- Use quotes for exact phrases: `\"error handling\"`\n" +
		"- Escape special regex characters: `\\.`, `\\*`, `\\+`, etc.\n"
}

// generateExamples creates relevant examples based on the objective
func generateExamples(objective, repositoryHint string) []guideExample {
	examples := []guideExample{}

	objLower := strings.ToLower(objective)

	// Detect common patterns in the objective
	if strings.Contains(objLower, "function") || strings.Contains(objLower, "method") {
		examples = append(examples, guideExample{
			Description: "Find function definitions",
			Query:       "func.*\\w+",
		})
		if repositoryHint != "" {
			examples = append(examples, guideExample{
				Description: fmt.Sprintf("Find functions in %s repository", repositoryHint),
				Query:       fmt.Sprintf("repo:%s func.*\\w+", repositoryHint),
			})
		}
	}

	if strings.Contains(objLower, "http") || strings.Contains(objLower, "handler") || strings.Contains(objLower, "api") {
		examples = append(examples, guideExample{
			Description: "Find HTTP handlers",
			Query:       "func.*Handler",
		})
		examples = append(examples, guideExample{
			Description: "Find HTTP route definitions",
			Query:       "(Handle|Route|GET|POST).*http",
		})
	}

	if strings.Contains(objLower, "config") || strings.Contains(objLower, "settings") {
		examples = append(examples, guideExample{
			Description: "Find configuration files",
			Query:       "file:(config|settings)\\.(json|yaml|toml|ini)",
		})
		examples = append(examples, guideExample{
			Description: "Find configuration code",
			Query:       "content:(config|configuration|settings)",
		})
	}

	if strings.Contains(objLower, "test") {
		examples = append(examples, guideExample{
			Description: "Find test files",
			Query:       "file:(_test|.test|.spec)\\.",
		})
		examples = append(examples, guideExample{
			Description: "Find test functions",
			Query:       "func Test.*|describe\\(|it\\(",
		})
	}

	if strings.Contains(objLower, "error") || strings.Contains(objLower, "exception") {
		examples = append(examples, guideExample{
			Description: "Find error handling code",
			Query:       "(error|Error|exception|Exception).*return",
		})
		examples = append(examples, guideExample{
			Description: "Find error definitions",
			Query:       "type.*Error|class.*Error",
		})
	}

	if strings.Contains(objLower, "import") || strings.Contains(objLower, "dependency") {
		examples = append(examples, guideExample{
			Description: "Find import statements",
			Query:       "^(import|require|use)\\s+",
		})
	}

	if strings.Contains(objLower, "class") {
		examples = append(examples, guideExample{
			Description: "Find class definitions",
			Query:       "class\\s+\\w+",
		})
	}

	if strings.Contains(objLower, "interface") {
		examples = append(examples, guideExample{
			Description: "Find interface definitions",
			Query:       "interface\\s+\\w+",
		})
	}

	// If no specific patterns matched, provide general examples
	if len(examples) == 0 {
		examples = append(examples,
			guideExample{
				Description: "Search for specific text",
				Query:       objective,
			},
			guideExample{
				Description: "Search with regex pattern",
				Query:       fmt.Sprintf(".*%s.*", objective),
			},
		)
		if repositoryHint != "" {
			examples = append(examples, guideExample{
				Description: fmt.Sprintf("Search in %s repository", repositoryHint),
				Query:       fmt.Sprintf("repo:%s %s", repositoryHint, objective),
			})
		}
	}

	return examples
}
