// Package plugin holds the kamar plugin for coding agents: its hooks, the maintain-brain skill and the OpenCode plugin.
package plugin

import _ "embed"

// Skill is the maintain-brain skill, for the agents that get it from kamar setup rather than from a plugin.
//
//go:embed skills/maintain-brain/SKILL.md
var Skill []byte

// OpenCode is the plugin kamar setup installs in OpenCode.
//
//go:embed opencode/kamar.js
var OpenCode []byte
