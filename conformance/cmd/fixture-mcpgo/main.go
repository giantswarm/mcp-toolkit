// Command fixture-mcpgo serves an mcp-go MCP server wired with the toolkit as
// a Giant Swarm server is, for the conformance runner to test.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	brandmcpgo "github.com/giantswarm/mcp-toolkit/brand/mcpgo"
	"github.com/giantswarm/mcp-toolkit/conformance/internal/serve"
	"github.com/giantswarm/mcp-toolkit/httpx"
	tooldescmcpgo "github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo"
	"github.com/giantswarm/mcp-toolkit/toolpolicy"
	policymcpgo "github.com/giantswarm/mcp-toolkit/toolpolicy/mcpgo"
)

type pods struct {
	Items []string `json:"items"`
}

func main() {
	listen := flag.String("listen", "127.0.0.1:38591", "address to listen on")
	flag.Parse()

	s := server.NewMCPServer("conformance-mcpgo", "0.0.0",
		server.WithToolCapabilities(false),
		brandmcpgo.WithGiantSwarmIcon(),
		policymcpgo.New(toolpolicy.Options{MaxResultBytes: 1 << 20}),
	)
	s.AddTool(mcp.NewTool("list_pods",
		tooldescmcpgo.Describe("List pods in a namespace.", ""),
		mcp.WithString("namespace", mcp.Description("The namespace.")),
		mcp.WithOutputSchema[pods](),
		mcp.WithToolAnnotation(mcp.ToolAnnotation{
			ReadOnlyHint: new(true), DestructiveHint: new(false), IdempotentHint: new(true), OpenWorldHint: new(false),
		}),
	), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcp.NewToolResultStructuredOnly(pods{Items: []string{}}), nil
	})

	mux := http.NewServeMux()
	mux.Handle("/mcp", httpx.ProtectOrigin(server.NewStreamableHTTPServer(s, server.WithEndpointPath("/mcp"))))
	if err := serve.Run(*listen, mux); err != nil {
		fmt.Fprintln(os.Stderr, "fixture-mcpgo:", err)
		os.Exit(1)
	}
}
