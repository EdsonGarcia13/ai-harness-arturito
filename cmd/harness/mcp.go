package main

import (
	"context"
	"github.com/EdsonGarcia13/enterprise-ai-harness/internal/review"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func register[In, Out any](server *mcp.Server, name, description string, f func(In) (Out, error)) {
	closed := false
	tool := &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closed}}
	mcp.AddTool(server, tool, func(_ context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		out, err := f(in)
		return nil, out, err
	})
}

func serve(ctx context.Context, c *review.Catalog) error {
	server := mcp.NewServer(&mcp.Implementation{Name: "enterprise-ai-harness", Version: "0.1.0"}, nil)
	register(server, "search_knowledge", "Search fictional engineering notes by keyword. Returns matching documents with source paths.", c.Search)
	register(server, "trace_dependencies", "Trace a service's dependencies and owners in the synthetic catalog.", c.Trace)
	register(server, "review_refund", "Classify a fictional USD refund in cents. Never approves or transfers funds.", c.Refund)
	return server.Run(ctx, &mcp.StdioTransport{})
}
