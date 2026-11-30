package gosdk_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/brand/gosdk"
	"github.com/giantswarm/mcp-toolkit/brand/mcpgo"
)

func TestNativeIconPreservesWireRepresentation(t *testing.T) {
	expected, err := json.Marshal(mcpgo.GiantSwarmIcon())
	require.NoError(t, err)
	actual, err := json.Marshal(gosdk.GiantSwarmIcon())
	require.NoError(t, err)
	require.JSONEq(t, string(expected), string(actual))
}
