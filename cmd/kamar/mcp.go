package main

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
)

func newMCPCmd() *cobra.Command {
	var forStrange bool
	var conversation string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Serve kamar to Claude Code over MCP, on standard input and output",
		Long: `Serve kamar to Claude Code over the Model Context Protocol, on standard input and output: its tasks, the pull
requests and releases it follows with their briefs, and work to queue, stop or publish.

Add it to Claude Code with:

  claude mcp add --scope user kamar -- kamar mcp`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Open("")
			if err != nil {
				return err
			}
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			exec := k.exec(factory.Factory{})
			s := &mcp.Server{Store: k.store, Config: cfg, Version: release, Strange: forStrange, Conversation: conversation,
				Publish: func(ctx context.Context, t store.Task) (github.Opened, error) { return exec.Publish(ctx, t) }}
			if conversation != "" {
				c, err := k.store.GetConversation(conversation)
				if err != nil {
					return err
				}
				s.Project = c.Project
			}
			return s.Serve(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&forStrange, "strange", false, "serve Strange's tools, which propose work instead of queueing it")
	cmd.Flags().StringVar(&conversation, "conversation", "", "the conversation of Strange's that proposals belong to")
	_ = cmd.Flags().MarkHidden("strange")
	_ = cmd.Flags().MarkHidden("conversation")
	return cmd
}
