package main

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/fileutil"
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

func registerUIResource(server *mcp.Server) {
	server.AddResource(&mcp.Resource{
		URI:         arturitoAppURI,
		Name:        "Arturito Card UI",
		Title:       "Arturito Plug-In Bot UI",
		Description: "Interactive project switcher, status, verified rule, and Kafka blast-radius card for Arturito.",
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
}

func registerUIApp(server *mcp.Server, p *review.Project) {
	registerUIResource(server)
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

func registerPluginUIApp(server *mcp.Server, host *pluginHost) {
	registerUIResource(server)
	closed := false
	mcp.AddTool(server, &mcp.Tool{
		Name:        "arturito_dashboard",
		Title:       "Arturito",
		Description: "Open Arturito's interactive project switcher, health diagnostics, drift guardrails, and distributed Kafka topology dashboard.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closed},
		Meta:        arturitoPaneMeta(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ dashboardInput) (*mcp.CallToolResult, review.DashboardSnapshot, error) {
		out, err := host.Dashboard(ctx)
		return nil, out, err
	})

	// App-only tools (hidden from the LLM — human-driven UI controls only, zero model tokens).
	mcp.AddTool(server, &mcp.Tool{
		Name:        "arturito_app_status",
		Description: "App-only live refresh for the Arturito dashboard.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closed},
		Meta:        arturitoAppOnlyMeta(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ dashboardInput) (*mcp.CallToolResult, review.DashboardSnapshot, error) {
		out, err := host.Dashboard(ctx)
		return nil, out, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "arturito_app_impact",
		Description: "App-only interactive blast-radius lookup for the active project.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closed},
		Meta:        arturitoAppOnlyMeta(),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in review.ImpactInput) (*mcp.CallToolResult, review.ImpactResult, error) {
		out, err := host.Current().Impact(in)
		return nil, out, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "arturito_app_switch_profile",
		Description: "App-only live project switcher driven by the human operator in the Arturito UI.",
		Annotations: &mcp.ToolAnnotations{OpenWorldHint: &closed},
		Meta:        arturitoAppOnlyMeta(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in switchProjectInput) (*mcp.CallToolResult, review.DashboardSnapshot, error) {
		out, err := host.SwitchProject(ctx, in)
		return nil, out, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "arturito_app_create_project",
		Description: "App-only project creator driven by the human operator in the Arturito UI.",
		Annotations: &mcp.ToolAnnotations{OpenWorldHint: &closed},
		Meta:        arturitoAppOnlyMeta(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createProjectInput) (*mcp.CallToolResult, review.DashboardSnapshot, error) {
		out, err := host.CreateProject(ctx, in)
		return nil, out, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "arturito_app_link_profile",
		Description: "App-only external profile linker driven by the human operator in the Arturito UI.",
		Annotations: &mcp.ToolAnnotations{OpenWorldHint: &closed},
		Meta:        arturitoAppOnlyMeta(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in linkProfileInput) (*mcp.CallToolResult, review.DashboardSnapshot, error) {
		out, err := host.LinkProfile(ctx, in)
		return nil, out, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "arturito_app_add_repo",
		Description: "App-only repository onboarding driven by the human operator in the Arturito UI (registers repo, auto-detects schema/Kafka watches, and updates topology).",
		Annotations: &mcp.ToolAnnotations{OpenWorldHint: &closed},
		Meta:        arturitoAppOnlyMeta(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in addRepoUIInput) (*mcp.CallToolResult, review.DashboardSnapshot, error) {
		out, err := host.AddRepo(ctx, in)
		return nil, out, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "arturito_app_remove_repo",
		Description: "App-only repository removal driven by the human operator in the Arturito UI (unregisters repo and its own watches without touching other repos).",
		Annotations: &mcp.ToolAnnotations{OpenWorldHint: &closed},
		Meta:        arturitoAppOnlyMeta(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in removeRepoUIInput) (*mcp.CallToolResult, review.DashboardSnapshot, error) {
		out, err := host.RemoveRepo(ctx, in)
		return nil, out, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "arturito_app_pick_directory",
		Description: "App-only native OS folder picker so the human operator can browse for a local repository directory.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closed},
		Meta:        arturitoAppOnlyMeta(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in pickPathInput) (*mcp.CallToolResult, pickPathResult, error) {
		out, err := pickNativeDirectory(ctx, in.Title)
		return nil, out, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "arturito_app_pick_file",
		Description: "App-only native OS file picker so the human operator can browse for an existing .profile.json file.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closed},
		Meta:        arturitoAppOnlyMeta(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in pickPathInput) (*mcp.CallToolResult, pickPathResult, error) {
		out, err := pickNativeProfileFile(ctx, in.Title)
		return nil, out, err
	})
}

func resolvePluginProfile(pluginData, activePtr string) (string, error) {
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

	candidates := []string{activePtr}
	legacyPtr := filepath.Join(absDir, "active-profile.txt")
	if !strings.EqualFold(filepath.Clean(activePtr), filepath.Clean(legacyPtr)) {
		candidates = append(candidates, legacyPtr)
	}
	for i, ptr := range candidates {
		raw, err := fileutil.Read(ptr)
		if err == nil {
			if target := strings.TrimSpace(string(raw)); target != "" {
				if _, err := os.Stat(target); err == nil {
					// Persist inherited legacy selection once into the host's own pointer
					// so later standalone changes to active-profile.txt do not overwrite it.
					if i > 0 {
						if err := fileutil.Replace(activePtr, []byte(target+"\n")); err != nil {
							return "", err
						}
					}
					return target, nil
				}
				return "", fmt.Errorf("selected project unavailable: review %s", ptr)
			}
			continue
		}
		if !os.IsNotExist(err) {
			return "", err
		}
	}
	defaultProfile := filepath.Join(absDir, "default.profile.json")
	if _, err := os.Stat(defaultProfile); os.IsNotExist(err) {
		if _, err := review.InitProject(absDir, "default", review.ModelConfigured()); err != nil {
			return "", err
		}
	}
	return defaultProfile, nil
}
