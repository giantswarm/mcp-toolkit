package tooldesctest_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/tooldesc/gosdk"
	"github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo"
	"github.com/giantswarm/mcp-toolkit/tooldesc/tooldesctest"
)

const header = "# The tools"

// recorder is a testing.TB that records failures instead of failing.
type recorder struct {
	testing.TB
	errors, fatals []string
}

func (r *recorder) Helper() {}

func (r *recorder) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func (r *recorder) Fatalf(format string, args ...any) {
	r.fatals = append(r.fatals, fmt.Sprintf(format, args...))
}

func newServer() *server.MCPServer {
	s := server.NewMCPServer("test", "0")
	s.AddTool(mcp.NewTool("list_pods", mcpgo.Describe("List pods.", "")), nil)
	return s
}

func TestAssertServerDoc_WritesThenPasses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tools.md")
	t.Setenv(tooldesctest.UpdateEnv, "1")
	tooldesctest.AssertServerDoc(t, newServer(), header, path)
	want, err := mcpgo.RenderServerDoc(newServer(), header)
	require.NoError(t, err)
	got, err := os.ReadFile(filepath.Clean(path))
	require.NoError(t, err)
	require.Equal(t, want, string(got))

	t.Setenv(tooldesctest.UpdateEnv, "")
	tooldesctest.AssertServerDoc(t, newServer(), header, path)
}

func TestAssertDoc_StalePageNamesTheLineAndTheSwitch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tools.md")
	require.NoError(t, os.WriteFile(path, []byte("# The tools\n\nold\n"), 0o600))
	r := &recorder{TB: t}
	tooldesctest.AssertDoc(r, []mcp.Tool{mcp.NewTool("list_pods", mcpgo.Describe("List pods.", ""))}, header, path)
	require.Empty(t, r.fatals)
	require.Equal(t, []string{path + " is out of date at line 3: run the test with TOOLS_DOC_UPDATE=1 to rewrite it"}, r.errors)
}

func TestAssertDoc_MissingPageNamesTheSwitch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tools.md")
	r := &recorder{TB: t}
	tooldesctest.AssertDoc(r, nil, header, path)
	require.Equal(t, []string{path + " does not exist: run the test with TOOLS_DOC_UPDATE=1 to write it"}, r.fatals)
}

func TestAssertFile_WritesThenPasses(t *testing.T) {
	for name, render := range map[string]func() (string, error){
		"mcp-go": func() (string, error) { return mcpgo.RenderServerDoc(newServer(), header) },
		"go-sdk": func() (string, error) {
			tool := &sdk.Tool{Name: "list_pods", Description: gosdk.Describe("List pods.", ""), InputSchema: map[string]any{"type": "object"}}
			return gosdk.RenderDoc([]*sdk.Tool{tool}, header)
		},
	} {
		t.Run(name, func(t *testing.T) {
			page, err := render()
			require.NoError(t, err)
			path := filepath.Join(t.TempDir(), "tools.md")
			t.Setenv(tooldesctest.UpdateEnv, "1")
			tooldesctest.AssertDocFile(t, path, page)
			got, err := os.ReadFile(filepath.Clean(path))
			require.NoError(t, err)
			require.Equal(t, page, string(got))

			t.Setenv(tooldesctest.UpdateEnv, "")
			r := &recorder{TB: t}
			tooldesctest.AssertDocFile(r, path, page)
			require.Empty(t, r.errors)
			require.Empty(t, r.fatals)
		})
	}
}

func TestAssertFile_StaleFileNamesTheLineAndTheSwitch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tools.md")
	require.NoError(t, os.WriteFile(path, []byte("a\nb\nc\n"), 0o600))
	r := &recorder{TB: t}
	tooldesctest.AssertDocFile(r, path, "a\nb\nd\n")
	require.Empty(t, r.fatals)
	require.Equal(t, []string{path + " is out of date at line 3: run the test with TOOLS_DOC_UPDATE=1 to rewrite it"}, r.errors)
}

func TestAssertFile_MissingFileNamesTheSwitch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tools.md")
	r := &recorder{TB: t}
	tooldesctest.AssertDocFile(r, path, "a\n")
	require.Equal(t, []string{path + " does not exist: run the test with TOOLS_DOC_UPDATE=1 to write it"}, r.fatals)
}
