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

func TestSummary_Refusals(t *testing.T) {
	require.NoError(t, tooldesc.Summary(strings.Repeat("é", tooldesc.SummaryMax)))
	require.Error(t, tooldesc.Summary(strings.Repeat("x", tooldesc.SummaryMax+1)))
	require.Error(t, tooldesc.Summary("List pods.\nAnd more."))
}
