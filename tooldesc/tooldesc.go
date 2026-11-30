package tooldesc

import "github.com/giantswarm/mcp-toolkit/internal/tooldoc"

// SummaryMax is the first-line discovery budget in runes.
const SummaryMax = tooldoc.SummaryMax

// Budget limits tool and parameter descriptions.
type Budget = tooldoc.Budget

// DefaultBudget bounds descriptions and distinct summary prefixes.
var DefaultBudget = tooldoc.DefaultBudget

// Conventions configures the convention checks of the SDK adapters.
type Conventions = tooldoc.Conventions

// Description joins summary and details with a blank line after validation.
func Description(summary, details string) (string, error) {
	return tooldoc.Description(summary, details)
}

// Summary validates the first-line discovery budget.
func Summary(summary string) error { return tooldoc.Summary(summary) }
