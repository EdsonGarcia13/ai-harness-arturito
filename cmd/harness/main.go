package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/EdsonGarcia13/ai-harness-arturito/internal/review"
	"github.com/spf13/cobra"
)

func main() {
	c, err := review.Load()
	if err == nil {
		err = command(c).ExecuteContext(context.Background())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "harness:", err)
		os.Exit(1)
	}
}

func write(cmd *cobra.Command, v any, err error) error {
	if err != nil {
		return err
	}
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func command(c *review.Catalog) *cobra.Command {
	root := &cobra.Command{
		Use:   "harness",
		Short: "Arturito | Plug-in engineering bot for legacy & distributed systems",
		Long: `   ╭─┴─╮
  ╭┤◉ ◉├╮  ARTURITO · Local Plug-In Engineering Harness
  ╰┤ ‿ ├╯  "Bzz-click! Evidence first, zero regressions."
   ╰┬─┬╯

Plug into legacy repos and distributed microservices with SHA-256-verified rules,
glob schema watches, Kafka blast-radius tracing, and read-only MCP tools.`,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	var vault, profile string
	var stats, exact, keywords bool
	var after string
	withProject := func(fn func(*review.Project) error) error {
		if vault != "" || profile == "" {
			return fmt.Errorf("use --profile alone to select a project")
		}
		p, err := review.OpenProject(profile)
		if err != nil {
			return err
		}
		defer p.Close()
		return fn(p)
	}
	ask := &cobra.Command{Use: "ask QUERY", Short: "Search one project by terms and local embeddings", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withProject(func(p *review.Project) error {
				out, s, err := p.Ask(cmd.Context(), review.ProjectQuery{Query: args[0], Exact: exact, Keywords: keywords})
				if err != nil {
					return err
				}
				if stats {
					if err := json.NewEncoder(cmd.ErrOrStderr()).Encode(s); err != nil {
						return err
					}
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(out)
			})
		}}
	ask.Flags().BoolVar(&stats, "stats", false, "Report window and embedding counts on stderr")
	ask.Flags().BoolVar(&exact, "exact", false, "Require a unique heading and skip semantic fallback")
	ask.Flags().BoolVar(&keywords, "keywords", false, "Search terms without loading an embedding model")
	index := &cobra.Command{Use: "index", Short: "Refresh a project's local embedding cache", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		return withProject(func(p *review.Project) error {
			stats, err := p.Index(cmd.Context())
			return write(cmd, stats, err)
		})
	}}
	recall := &cobra.Command{Use: "recall KEYS", Short: "Check reviewed facts by exact comma-separated keys", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withProject(func(p *review.Project) error {
				out, err := p.Recall(review.RecallInput{Keys: args[0], After: after})
				return write(cmd, out, err)
			})
		}}
	recall.Flags().StringVar(&after, "after", "", "Continue a prefix listing from next_after")
	var compact bool
	route := &cobra.Command{Use: "route", Short: "Choose context for one task read from stdin", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return withProject(func(p *review.Project) error {
				raw, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), 32769))
				if err != nil || len(raw) > 32768 {
					return fmt.Errorf("invalid or oversized task")
				}
				out, err := p.Route(review.RouteInput{Task: string(raw)})
				if err != nil {
					return err
				}
				if compact && out.Mode == "preload" {
					return json.NewEncoder(cmd.OutOrStdout()).Encode(out.Compact())
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(out)
			})
		}}
	route.Flags().BoolVar(&compact, "compact", false, "Group current reviewed facts in a compact table for one-shot context")
	impact := &cobra.Command{Use: "impact TARGET", Short: "Trace distributed sync and Kafka blast radius for a service, topic, or event", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withProject(func(p *review.Project) error {
				out, err := p.Impact(review.ImpactInput{Target: args[0]})
				return write(cmd, out, err)
			})
		}}

	// Operator-only local lifecycle commands (never exposed over MCP).
	var initName string
	var initSemantic bool
	initCmd := &cobra.Command{Use: "init DIR", Short: "Scaffold a new local project workspace outside Git", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			out, err := review.InitProject(args[0], initName, initSemantic)
			return write(cmd, out, err)
		}}
	initCmd.Flags().StringVar(&initName, "name", "project", "Profile filename prefix (e.g. orders-platform)")
	initCmd.Flags().BoolVar(&initSemantic, "semantic", false, "Enable local EmbeddingGemma 2 semantic search and SQLite vector cache in the generated profile")

	var syncFetch, syncAccept bool
	syncCmd := &cobra.Command{Use: "sync", Short: "Check git freshness, pinned checks, and glob watches (use --accept after review)", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if vault != "" || profile == "" {
				return fmt.Errorf("use --profile alone to select a project")
			}
			out, err := review.SyncProject(cmd.Context(), profile, review.SyncOptions{Fetch: syncFetch, Accept: syncAccept})
			return write(cmd, out, err)
		}}
	syncCmd.Flags().BoolVar(&syncFetch, "fetch", false, "Run read-only git fetch on registered repos before checking drift")
	syncCmd.Flags().BoolVar(&syncAccept, "accept", false, "Accept reviewed check/watch digests and update local sync state")

	var doctorStrict bool
	doctorCmd := &cobra.Command{Use: "doctor", Short: "Run pre-flight health checks across rules, watches, vault headings, topology, and repos", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if vault != "" || profile == "" {
				return fmt.Errorf("use --profile alone to select a project")
			}
			out, err := review.DoctorProject(cmd.Context(), profile)
			if err != nil {
				return err
			}
			if err := write(cmd, out, nil); err != nil {
				return err
			}
			if doctorStrict && !out.Healthy {
				return errors.New("doctor found issues requiring operator attention")
			}
			return nil
		}}
	doctorCmd.Flags().BoolVar(&doctorStrict, "strict", false, "Return nonzero exit code when issues are detected")

	ruleCmd := &cobra.Command{Use: "rule", Short: "Operator-only commands to add or refresh approved rules"}
	var ruleKey, ruleFact, ruleException, ruleSource, ruleTest, ruleRepo, ruleTestRepo, ruleRefs string
	var ruleReplace, ruleAllowDowngrade bool
	ruleAddCmd := &cobra.Command{Use: "add", Short: "Create or update an approved local rule with SHA-256 verification", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if vault != "" || profile == "" {
				return fmt.Errorf("use --profile alone to select a project")
			}
			var refs []string
			if strings.TrimSpace(ruleRefs) != "" {
				refs = strings.Split(ruleRefs, ",")
			}
			out, err := review.AddRule(profile, review.AddRuleInput{
				Key:            ruleKey,
				Fact:           ruleFact,
				Exception:      ruleException,
				Source:         ruleSource,
				Test:           ruleTest,
				Repo:           ruleRepo,
				TestRepo:       ruleTestRepo,
				ExternalRefs:   refs,
				Replace:        ruleReplace,
				AllowDowngrade: ruleAllowDowngrade,
			})
			return write(cmd, out, err)
		}}
	ruleAddCmd.Flags().StringVar(&ruleKey, "key", "", "Lowercase dotted rule key (e.g. orders.v1.retry)")
	ruleAddCmd.Flags().StringVar(&ruleFact, "fact", "", "Concise single-line invariant or business rule")
	ruleAddCmd.Flags().StringVar(&ruleException, "exception", "", "Known exception (optional when creating an observed rule)")
	ruleAddCmd.Flags().StringVar(&ruleSource, "source", "", "Source file proving the rule")
	ruleAddCmd.Flags().StringVar(&ruleTest, "test", "", "Regression/characterization test file (omit to mark status=observed)")
	ruleAddCmd.Flags().StringVar(&ruleRepo, "repo", "", "Registered repo name for portable relative source path")
	ruleAddCmd.Flags().StringVar(&ruleTestRepo, "test-repo", "", "Registered repo name for test file (defaults to --repo)")
	ruleAddCmd.Flags().StringVar(&ruleRefs, "refs", "", "Optional comma-separated external references (e.g. JIRA-123,ADR-04)")
	ruleAddCmd.Flags().BoolVar(&ruleReplace, "replace", false, "Explicitly replace an existing rule after reviewing the prior wording")
	ruleAddCmd.Flags().BoolVar(&ruleAllowDowngrade, "allow-downgrade", false, "Explicitly permit downgrading a reviewed rule to observed")

	var refreshUnchanged bool
	var refreshFact, refreshException string
	ruleRefreshCmd := &cobra.Command{Use: "refresh KEY", Short: "Refresh SHA-256 digests for one reviewed rule after verifying its meaning", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if vault != "" || profile == "" {
				return fmt.Errorf("use --profile alone to select a project")
			}
			out, err := review.RefreshRule(profile, review.RefreshRuleInput{
				Key:              args[0],
				MeaningUnchanged: refreshUnchanged,
				NewFact:          refreshFact,
				NewException:     refreshException,
			})
			return write(cmd, out, err)
		}}
	ruleRefreshCmd.Flags().BoolVar(&refreshUnchanged, "unchanged", false, "Confirm the rule meaning still holds after reviewing the source/test diff")
	ruleRefreshCmd.Flags().StringVar(&refreshFact, "fact", "", "Updated single-line rule wording when behavior changed")
	ruleRefreshCmd.Flags().StringVar(&refreshException, "exception", "", "Updated exception wording when behavior changed")
	ruleCmd.AddCommand(ruleAddCmd, ruleRefreshCmd)

	repoCmd := &cobra.Command{Use: "repo", Short: "Operator-only commands to register local microservice repositories"}
	var repoName, repoBranch string
	var repoMaxAge int
	repoAddCmd := &cobra.Command{Use: "add PATH", Short: "Register a local repo, auto-detect schema/Kafka watches, and add a starter service to topology", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if vault != "" || profile == "" {
				return fmt.Errorf("use --profile alone to select a project")
			}
			out, err := review.AddRepo(cmd.Context(), profile, review.AddRepoInput{
				Path:        args[0],
				Name:        repoName,
				Branch:      repoBranch,
				MaxAgeHours: repoMaxAge,
			})
			return write(cmd, out, err)
		}}
	repoAddCmd.Flags().StringVar(&repoName, "name", "", "Optional short name for the repository (defaults to directory name)")
	repoAddCmd.Flags().StringVar(&repoBranch, "branch", "", "Optional remote tracking branch (auto-detected if git repo)")
	repoAddCmd.Flags().IntVar(&repoMaxAge, "max-age-hours", 0, "Optional sync TTL in hours (defaults to 72 when git branch detected)")
	repoRemoveCmd := &cobra.Command{Use: "remove NAME", Short: "Unregister a local repo and its own watches without altering other repos", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if vault != "" || profile == "" {
				return fmt.Errorf("use --profile alone to select a project")
			}
			out, err := review.RemoveRepo(cmd.Context(), profile, args[0])
			return write(cmd, out, err)
		}}
	repoCmd.AddCommand(repoAddCmd, repoRemoveCmd)

	root.AddCommand(ask, index, recall, route, impact, initCmd, syncCmd, doctorCmd, ruleCmd, repoCmd)
	root.AddCommand(&cobra.Command{
		Use:   "about",
		Short: "Meet Arturito (local plug-in diagnostics bot)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprint(cmd.OutOrStdout(), `   ╭─┴─╮
  ╭┤◉ ◉├╮  Bzz-click! I'm Arturito — your local plug-in engineering bot.
  ╰┤ ‿ ├╯  I guard legacy invariants, watch schemas for drift, and map
   ╰┬─┬╯   Kafka/microservice blast radius so your AI agent never guesses.

Quick start:
  harness init ../my-project-harness --name my-project
  harness sync   --profile ../my-project-harness/my-project.profile.json --fetch
  harness doctor --profile ../my-project-harness/my-project.profile.json
  harness impact --profile ../my-project-harness/my-project.profile.json <service|topic|event>
`)
			return err
		},
	})
	var offset int
	withNotes := func(fn func(review.Notes) error) error {
		if vault == "" {
			return fn(review.EmbeddedNotes())
		}
		folder, err := os.OpenRoot(vault)
		if err != nil {
			return fmt.Errorf("cannot open the selected vault directory: %w", err)
		}
		defer folder.Close()
		return fn(review.Notes{Files: folder.FS()})
	}
	find := &cobra.Command{Use: "find KEYWORDS", Short: "Find short Markdown excerpts with revision references", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withNotes(func(notes review.Notes) error {
				out, err := notes.Find(review.SearchInput{Query: args[0]})
				return write(cmd, out, err)
			})
		}}
	read := &cobra.Command{Use: "read REF", Short: "Read one section returned by find", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("profile") {
				return withProject(func(p *review.Project) error {
					out, err := p.Read(review.SectionInput{Ref: args[0], Offset: offset})
					return write(cmd, out, err)
				})
			}
			return withNotes(func(notes review.Notes) error {
				out, err := notes.Read(review.SectionInput{Ref: args[0], Offset: offset})
				return write(cmd, out, err)
			})
		}}
	read.Flags().IntVar(&offset, "offset", 0, "Character offset from next_offset")
	var mcpUI, mcpPromptHook bool
	var pluginData string
	server := &cobra.Command{Use: "mcp", Short: "Serve read-only MCP tools over stdin/stdout", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(pluginData) != "" {
				host, err := openPluginHost(pluginData)
				if err != nil {
					return err
				}
				defer host.Close()
				return servePluginHost(cmd.Context(), host, mcpPromptHook)
			}
			if cmd.Flags().Changed("profile") {
				return withProject(func(p *review.Project) error { return serveProject(cmd.Context(), p, mcpUI, mcpPromptHook) })
			}
			if mcpPromptHook {
				return errors.New("--prompt-hook requires --profile or --plugin-data")
			}
			if vault == "" {
				return serve(cmd.Context(), c, nil)
			}
			return withNotes(func(notes review.Notes) error { return serve(cmd.Context(), c, &notes) })
		}}
	server.Flags().BoolVar(&mcpUI, "ui", false, "Enable Arturito MCP App inline cards and interactive side-pane/sidebar dashboard")
	server.Flags().BoolVar(&mcpPromptHook, "prompt-hook", false, "Expose arturito_prompt for a host-configured hook with --profile or --plugin-data")
	server.Flags().StringVar(&pluginData, "plugin-data", "", "Plugin data directory (auto-initializes default profile or uses ARTURITO_PROFILE / active-profile.txt, with UI enabled)")
	semantic := &cobra.Command{Use: "semantic QUERY", Short: "Rank sections by local multilingual embeddings", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withNotes(func(notes review.Notes) error {
				out, err := notes.Semantic(review.SearchInput{Query: args[0]})
				return write(cmd, out, err)
			})
		}}
	for _, sub := range []*cobra.Command{ask, index, read, server, recall, route, impact, syncCmd, doctorCmd, ruleAddCmd, ruleRefreshCmd, repoAddCmd, repoRemoveCmd} {
		sub.Flags().StringVar(&profile, "profile", "", "Trusted local project JSON outside the vault")
	}
	for _, sub := range []*cobra.Command{find, read, server, semantic} {
		sub.Flags().StringVar(&vault, "vault", "", "Read-only Markdown folder for find and read")
		root.AddCommand(sub)
	}
	root.AddCommand(
		&cobra.Command{Use: "search KEYWORDS", Short: "Find source documents by keyword", Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				out, err := c.Search(review.SearchInput{Query: args[0]})
				return write(cmd, out, err)
			}},
		&cobra.Command{Use: "trace SERVICE", Short: "Show downstream dependencies and their owners", Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				out, err := c.Trace(review.GraphInput{Service: args[0]})
				return write(cmd, out, err)
			}},
		&cobra.Command{Use: "review CENTS", Short: "Classify a refund in USD cents without executing it", Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				cents, err := strconv.ParseInt(args[0], 10, 64)
				if err != nil {
					return fmt.Errorf("expected whole USD cents, received %q", args[0])
				}
				out, err := c.Refund(review.RefundInput{Cents: cents})
				return write(cmd, out, err)
			}},
	)
	return root
}
