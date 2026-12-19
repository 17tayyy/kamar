// Package plugin is kamar's plugin for Claude Code, kept inside kamar so that kamar can install it on any computer.
package plugin

import "embed"

//go:embed all:.claude-plugin hooks skills types .mcp.json
var Files embed.FS
