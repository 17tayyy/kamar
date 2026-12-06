package memory

import (
	"testing"

	"github.com/17tayyy/wong/memory/product"
)

func TestTheBrainsCoreRunsAsKamar(t *testing.T) {
	got := []any{product.Name, product.StateDir, product.ConfigDir, product.MaintainSkill, product.ServerNeedsSources}
	want := []any{"kamar", ".kamar", "kamar", "kamar:maintain-brain", true}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("product = %v, want %v", got, want)
			break
		}
	}
}
