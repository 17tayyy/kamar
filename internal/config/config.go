// Package config reads kamar's settings and secrets from its folder in the user's config folder.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Config is kamar.yaml: the repositories kamar works on, and how it takes work from Linear.
type Config struct {
	Linear Linear `yaml:"linear"`
	Repos  []Repo `yaml:"repos"`
}

// Linear is how kamar takes issues: the label that hands an issue to kamar, and how often it looks.
type Linear struct {
	Label string `yaml:"label"`
	Every string `yaml:"every"`
}

// Repo is a repository kamar works on: where it is, as a path that may start with ~/ or a URL git can clone, the
// gates that judge its tasks, and the Linear issues that are its tasks.
type Repo struct {
	Source  string     `yaml:"source"`
	Base    string     `yaml:"base"`
	Gates   []string   `yaml:"gates"`
	Linear  LinearRepo `yaml:"linear"`
	Release Release    `yaml:"release"`
}

// Release says how a repository reaches production: with a tag that matches Tags, "v*" when neither is set, or with
// every merge into Branch.
type Release struct {
	Tags   string `yaml:"tags"`
	Branch string `yaml:"branch"`
}

// LinearRepo picks a repository's issues: those of a team, and of one project when Project is set. Started and Review
// name the states an issue moves to when kamar takes it and when its pull request is open; empty, it stays where it is.
type LinearRepo struct {
	Team    string `yaml:"team"`
	Project string `yaml:"project"`
	Started string `yaml:"started"`
	Review  string `yaml:"review"`
}

// Dir is kamar's config folder: kamar in the user's config folder.
func Dir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "kamar"), nil
}

// Load reads kamar.yaml from the config folder; a missing file is an empty config.
func Load() (Config, error) {
	dir, err := Dir()
	if err != nil {
		return Config{}, err
	}
	return LoadFile(filepath.Join(dir, "kamar.yaml"))
}

// LoadFile reads a config file; a missing file is an empty config.
func LoadFile(path string) (Config, error) {
	c := Config{Linear: Linear{Label: "kamar"}}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	for i, r := range c.Repos {
		if strings.TrimSpace(r.Source) == "" {
			return c, fmt.Errorf("%s: repo %d has no source", path, i+1)
		}
		if rest, ok := strings.CutPrefix(r.Source, "~/"); ok {
			home, err := os.UserHomeDir()
			if err != nil {
				return c, err
			}
			c.Repos[i].Source = filepath.Join(home, rest)
		}
	}
	if c.Linear.Label == "" {
		c.Linear.Label = "kamar"
	}
	return c, nil
}

// ReadSecret reads a secret kept in a file only its owner can read, saying how to make one when there is none.
func ReadSecret(path, howTo string) (string, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("no %s at %s: %s, and save it there, readable only by you (chmod 600)", filepath.Base(path), path, howTo)
	}
	if err != nil {
		return "", err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%s can be read by others: chmod 600 %s", path, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	secret := strings.TrimSpace(string(data))
	if secret == "" {
		return "", fmt.Errorf("%s is empty", path)
	}
	return secret, nil
}
