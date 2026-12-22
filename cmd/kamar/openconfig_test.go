package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/upgrade"
)

func TestKamarsRepositoryShipsOnMergeByWhatKamarTakes(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		version, settings string
		want              bool
	}{
		{"v1.0.0", "{on: true}", false},
		{"v1.0.0", "{}", false},
		{"v1.0.0", "{on: true, channel: main}", true},
		{"aaaaaaa", "{on: true}", true},
		{"aaaaaaa", "{on: true, channel: releases}", false},
	} {
		if err := os.WriteFile(filepath.Join(dir, "kamar.yaml"), []byte("update: "+c.settings+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := openConfig(&upgrade.Updater{Data: t.TempDir(), Version: c.version})
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.Get().ShipsOnMerge(config.Repo{}, config.DefaultUpdateRepo); got != c.want {
			t.Errorf("kamar %s with update: %s: its repository ships on merge %v, want %v", c.version, c.settings, got, c.want)
		}
	}
}
