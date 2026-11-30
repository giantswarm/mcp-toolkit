// Package tooldesctest keeps a server's docs/tools.md current in its tests:
// the page an SDK adapter renders, compared with the file, and written to it
// when the update switch is set.
//
// With mcp-go:
//
//	func TestToolsDocIsCurrent(t *testing.T) {
//		page, err := tooldescmcpgo.RenderServerDoc(newServer(), "# The tools")
//		require.NoError(t, err)
//		tooldesctest.AssertDocFile(t, "../../docs/tools.md", page)
//	}
//
// With the official Go SDK, render the tools the server registers:
//
//	page, err := tooldescgosdk.RenderDoc(tools, "# The tools")
//	require.NoError(t, err)
//	tooldesctest.AssertDocFile(t, "../../docs/tools.md", page)
//
// Run the test with TOOLS_DOC_UPDATE=1 to write the page.
package tooldesctest

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo"
)

// UpdateEnv is the environment variable that makes the assertions write the
// page instead of only comparing it.
const UpdateEnv = "TOOLS_DOC_UPDATE"

// AssertServerDoc is [AssertDoc] over the tools registered on s with AddTool
// or AddTools.
//
// Deprecated: Use [AssertDocFile] with
// [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.RenderServerDoc].
func AssertServerDoc(t testing.TB, s *server.MCPServer, header, path string) {
	t.Helper()
	page, err := mcpgo.RenderServerDoc(s, header)
	assertRendered(t, path, page, err)
}

// AssertDoc fails t unless the file at path holds the page
// [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.RenderDoc] renders for
// tools and header. With [UpdateEnv] set it writes the page first.
//
// Deprecated: Use [AssertDocFile] with
// [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.RenderDoc].
func AssertDoc(t testing.TB, tools []mcp.Tool, header, path string) {
	t.Helper()
	page, err := mcpgo.RenderDoc(tools, header)
	assertRendered(t, path, page, err)
}

func assertRendered(t testing.TB, path, page string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("render %s: %v", path, err)
		return
	}
	AssertDocFile(t, path, page)
}

// AssertDocFile fails t unless the file at path holds the rendered page, and
// names the first line that differs. With [UpdateEnv] set it writes the page
// to path first.
func AssertDocFile(t testing.TB, path, rendered string) {
	t.Helper()
	if os.Getenv(UpdateEnv) != "" {
		if err := os.WriteFile(path, []byte(rendered), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
			return
		}
	}
	got, err := os.ReadFile(filepath.Clean(path))
	if errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%s does not exist: run the test with %s=1 to write it", path, UpdateEnv)
		return
	}
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
		return
	}
	if string(got) != rendered {
		t.Errorf("%s is out of date at line %d: run the test with %s=1 to rewrite it", path, firstDiff(string(got), rendered), UpdateEnv)
	}
}

// firstDiff is the 1-based number of the first line where a and b differ.
func firstDiff(a, b string) int {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(al), len(bl)) {
		if al[i] != bl[i] {
			return i + 1
		}
	}
	return min(len(al), len(bl)) + 1
}
