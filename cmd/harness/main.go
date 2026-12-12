package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/EdsonGarcia13/enterprise-ai-harness/internal/review"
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
	root := &cobra.Command{Use: "harness", Short: "Explore service dependencies and review fictional refunds", SilenceUsage: true, SilenceErrors: true}
	root.CompletionOptions.DisableDefaultCmd = true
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
		&cobra.Command{Use: "mcp", Short: "Serve read-only MCP tools over stdin/stdout", Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error { return serve(cmd.Context(), c) }},
	)
	return root
}
