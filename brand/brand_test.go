package brand_test

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/brand"
)

const dataURIPrefix = "data:image/svg+xml;base64,"

func TestDataURI_DecodesToTheSVG(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"/>`)
	uri := brand.DataURI(svg)
	require.True(t, strings.HasPrefix(uri, dataURIPrefix))
	got, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(uri, dataURIPrefix))
	require.NoError(t, err)
	require.Equal(t, svg, got)
}

func TestGiantSwarmDataURI_DecodesToTheLogo(t *testing.T) {
	want, err := os.ReadFile("../internal/brand/giantswarm.svg")
	require.NoError(t, err)
	require.Equal(t, brand.DataURI(want), brand.GiantSwarmDataURI())
}
