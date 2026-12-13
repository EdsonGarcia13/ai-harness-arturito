package main

import (
	"context"
	_ "embed"
	"os"
	"path/filepath"
	"strings"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/review"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed ui/card.html
var embeddedArturitoCardHTML string

const (
	arturitoAppURI  = "ui://arturito/card.html"
	arturitoAppMIME = "text/html;profile=mcp-app"
)

func arturitoInlineMeta() mcp.Meta {
	return mcp.Meta{
		"ui": map[string]any{
			"resourceUri": arturitoAppURI,
		},
	}
}

func arturitoPaneMeta() mcp.Meta {
	return mcp.Meta{
		"ui": map[string]any{
			"resourceUri": arturitoAppURI,
		},
		"com.google.antigravity/ui": map[string]any{
			"entrypoints": []map[string]any{
				{"type": "aux_pane", "title": "Arturito"},
				{"type": "global", "title": "Arturito"},
			},
		},
	}
}

func arturitoAppOnlyMeta() mcp.Meta {
	return mcp.Meta{
		"ui": map[string]any{
			"visibility": []string{"app"},
		},
	}
}

func loadCardHTML() string {
	if override := strings.TrimSpace(os.Getenv("ARTURITO_APP_HTML")); override != "" {
		if raw, err := os.ReadFile(override); err == nil && len(raw) > 0 {
			return string(raw)
		}
	}
	return embeddedArturitoCardHTML
}

type dashboardInput struct{}

func registerUIApp(server *mcp.Server, p *review.Project) {
	server.AddResource(&mcp.Resource{
		URI:         arturitoAppURI,
		Name:        "Arturito Card UI",
		Title:       "Arturito Plug-In Bot UI",
		Description: "Interactive status, verified rule, and Kafka blast-radius card for Arturito.",
		MIMEType:    arturitoAppMIME,
		Meta: mcp.Meta{
			"ui": map[string]any{
				"prefersBorder": false,
			},
		},
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{
				{
					URI:      req.Params.URI,
					MIMEType: arturitoAppMIME,
					Text:     loadCardHTML(),
				},
			},
		}, nil
	})

	closed := false
	mcp.AddTool(server, &mcp.Tool{
		Name:        "arturito_dashboard",
		Title:       "Arturito",
		Description: "Open Arturito's interactive status, drift guardrails, and distributed Kafka topology dashboard.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closed},
		Meta:        arturitoPaneMeta(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ dashboardInput) (*mcp.CallToolResult, review.DashboardSnapshot, error) {
		out, err := p.Dashboard(ctx)
		return nil, out, err
	})

	// App-only tools (hidden from the LLM to keep model token usage at zero).
	mcp.AddTool(server, &mcp.Tool{
		Name:        "arturito_app_status",
		Description: "App-only live refresh for the Arturito dashboard.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closed},
		Meta:        arturitoAppOnlyMeta(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ dashboardInput) (*mcp.CallToolResult, review.DashboardSnapshot, error) {
		out, err := p.Dashboard(ctx)
		return nil, out, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "arturito_app_impact",
		Description: "App-only interactive blast-radius lookup for the Arturito dashboard.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closed},
		Meta:        arturitoAppOnlyMeta(),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in review.ImpactInput) (*mcp.CallToolResult, review.ImpactResult, error) {
		out, err := p.Impact(in)
		return nil, out, err
	})
}

func resolvePluginProfile(pluginData string) (string, error) {
	if env := strings.TrimSpace(os.Getenv("ARTURITO_PROFILE")); env != "" {
		return env, nil
	}
	absDir, err := filepath.Abs(pluginData)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(absDir, 0700); err != nil {
		return "", err
	}
	activePtr := filepath.Join(absDir, "active-profile.txt")
	if raw, err := os.ReadFile(activePtr); err == nil {
		if target := strings.TrimSpace(string(raw)); target != "" {
			return target, nil
		}
	}
	defaultProfile := filepath.Join(absDir, "default.profile.json")
	if _, err := os.Stat(defaultProfile); os.IsNotExist(err) {
		if _, err := review.InitProject(absDir, "default"); err != nil {
			return "", err
		}
	}
	return defaultProfile, nil
}
