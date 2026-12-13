package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"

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
	root := &cobra.Command{Use: "harness", Short: "Arturito | Trace services and review fictional refunds", SilenceUsage: true, SilenceErrors: true}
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
				return json.NewEncoder(cmd.OutOrStdout()).Encode(out)
			})
		}}
	root.AddCommand(ask, index, recall, route)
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
	server := &cobra.Command{Use: "mcp", Short: "Serve read-only MCP tools over stdin/stdout", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("profile") {
				return withProject(func(p *review.Project) error { return serveProject(cmd.Context(), p) })
			}
			if vault == "" {
				return serve(cmd.Context(), c, nil)
			}
			return withNotes(func(notes review.Notes) error { return serve(cmd.Context(), c, &notes) })
		}}
	semantic := &cobra.Command{Use: "semantic QUERY", Short: "Rank sections by local multilingual embeddings", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withNotes(func(notes review.Notes) error {
				out, err := notes.Semantic(review.SearchInput{Query: args[0]})
				return write(cmd, out, err)
			})
		}}
	for _, sub := range []*cobra.Command{ask, index, read, server, recall, route} {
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
