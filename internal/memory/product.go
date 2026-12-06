package memory

import "github.com/17tayyy/wong/memory/product"

// The brain's core takes kamar's identity from here, not from the defaults of its own module: a new version of
// github.com/17tayyy/wong that changed them would change what the hooks tell the agent and the marks of every
// MEMORY.md, which each computer would then upload again.
func init() {
	product.Name = "kamar"
	product.StateDir = ".kamar"
	product.ConfigDir = "kamar"
	product.MaintainSkill = "kamar:maintain-brain"
	product.ServerNeedsSources = true
}
