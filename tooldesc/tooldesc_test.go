package tooldesc_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/tooldesc"
)

func TestDescription_JoinsWithABlankLine(t *testing.T) {
	d, err := tooldesc.Description(" List pods. ", " Details. ")
	require.NoError(t, err)
	require.Equal(t, "List pods.\n\nDetails.", d)
}

func TestDescription_EmptyDetailsLeaveTheSummary(t *testing.T) {
	d, err := tooldesc.Description("List pods.", "  ")
	require.NoError(t, err)
	require.Equal(t, "List pods.", d)
}

func TestSummary_FitsExactlySummaryMax(t *testing.T) {
	require.NoError(t, tooldesc.Summary(strings.Repeat("é", tooldesc.SummaryMax)))
}

func TestSummary_Refusals(t *testing.T) {
	for name, summary := range map[string]string{
		"empty":     " ",
		"two lines": "List pods.\nAnd more.",
		"too long":  strings.Repeat("x", tooldesc.SummaryMax+1),
	} {
		t.Run(name, func(t *testing.T) {
			require.Error(t, tooldesc.Summary(summary))
		})
	}
}
