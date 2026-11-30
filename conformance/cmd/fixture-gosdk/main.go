// Command fixture-gosdk serves an official Go SDK MCP server wired with the
// toolkit as a Giant Swarm server is, for the conformance runner to test.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	brandgosdk "github.com/giantswarm/mcp-toolkit/brand/gosdk"
	"github.com/giantswarm/mcp-toolkit/conformance/internal/serve"
	"github.com/giantswarm/mcp-toolkit/httpx"
	tooldescgosdk "github.com/giantswarm/mcp-toolkit/tooldesc/gosdk"
	"github.com/giantswarm/mcp-toolkit/toolpolicy"
	policygosdk "github.com/giantswarm/mcp-toolkit/toolpolicy/gosdk"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:38592", "address to listen on")
	flag.Parse()

	s := mcp.NewServer(&mcp.Implementation{Name: "conformance-gosdk", Version: "0.0.0", Icons: []mcp.Icon{brandgosdk.GiantSwarmIcon()}}, nil)
	s.AddTool(&mcp.Tool{
		Name:         "list_pods",
		Description:  tooldescgosdk.Describe("List pods in a namespace.", ""),
		InputSchema:  json.RawMessage(`{"type":"object","properties":{"namespace":{"type":"string","description":"The namespace."}}}`),
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"items":{"type":"array","items":{"type":"string"}}},"required":["items"]}`),
		Annotations:  &mcp.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: new(false), IdempotentHint: true, OpenWorldHint: new(false)},
	}, policygosdk.New(toolpolicy.Options{MaxResultBytes: 1 << 20})(func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: `{"items":[]}`}},
			StructuredContent: map[string]any{"items": []string{}},
		}, nil
	}))

	mux := http.NewServeMux()
	mux.Handle("/mcp", httpx.ProtectOrigin(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true})))
	if err := serve.Run(*listen, mux); err != nil {
		fmt.Fprintln(os.Stderr, "fixture-gosdk:", err)
		os.Exit(1)
	}
}
