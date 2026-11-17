package main

import (
	"context"
	"net/http"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
)

func newMCPCmd() *cobra.Command {
	var forStrange, local bool
	var conversation string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Serve kamar to Claude Code over MCP, on standard input and output",
		Long: `Serve kamar to Claude Code over the Model Context Protocol, on standard input and output: its tasks, the pull
requests and releases it follows with their briefs, and work to queue, stop or publish.

On a computer connected to a kamar server with kamar worker connect, it serves that server's tasks, pull requests
and releases, so that any Claude Code session of yours can hand work to kamar and follow it; --local serves this
computer's own kamar instead. kamar's plugin for Claude Code brings it; without the plugin, add it with:

  claude mcp add --scope user kamar -- kamar mcp`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !forStrange && !local {
				if wc, err := loadWorker(); err == nil {
					c := wc.client()
					c.HTTP = &http.Client{Timeout: 3 * time.Minute}
					return bridge(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), c.MCP)
				}
			}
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
	cmd.Flags().BoolVar(&local, "local", false, "serve this computer's kamar, even when it is connected to a server")
	cmd.Flags().BoolVar(&forStrange, "strange", false, "serve Strange's tools, which propose work instead of queueing it")
	cmd.Flags().StringVar(&conversation, "conversation", "", "the conversation of Strange's that proposals belong to")
	_ = cmd.Flags().MarkHidden("strange")
	_ = cmd.Flags().MarkHidden("conversation")
	return cmd
}
