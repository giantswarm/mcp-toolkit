// Command tokenproxy lets the MCP conformance runner, which sends no
// credentials, test a protected server: it listens on a loopback address and
// forwards every request to the target with the bearer token from
// CONFORMANCE_TOKEN.
package main

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"

	"github.com/giantswarm/mcp-toolkit/conformance/internal/serve"
	"github.com/giantswarm/mcp-toolkit/conformance/internal/tokenproxy"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "tokenproxy:", err)
		os.Exit(1)
	}
}

func run() error {
	listen := flag.String("listen", "127.0.0.1:38590", "loopback address to listen on")
	target := flag.String("target", "", "base URL of the MCP server, such as https://mcp.example.com")
	flag.Parse()
	token := os.Getenv("CONFORMANCE_TOKEN")
	if token == "" {
		return errors.New("CONFORMANCE_TOKEN is not set")
	}
	u, err := url.Parse(*target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("-target must be an http or https URL, got %q", *target)
	}
	return serve.Run(*listen, tokenproxy.New(u, token))
}
