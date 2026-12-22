package main

import (
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/upgrade"
)

// openConfig reads kamar's settings, which take from up what kamar updates itself from when they do not say it.
func openConfig(up *upgrade.Updater) (*config.Live, error) {
	cfg, err := config.Open("")
	if err != nil {
		return nil, err
	}
	cfg.Follow(up.ChannelOf)
	return cfg, nil
}
