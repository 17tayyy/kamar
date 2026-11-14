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
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Config is kamar.yaml: the repositories kamar works on, how it takes work from Linear, how Strange talks and the
// digests it writes on its own.
type Config struct {
	Linear  Linear   `yaml:"linear"`
	Repos   []Repo   `yaml:"repos"`
	Strange Strange  `yaml:"strange"`
	Digests []Digest `yaml:"digests"`
}

// Strange is how the orchestrator runs: its model and effort, Claude Code's when empty, and the language it answers
// in when the user has not written in one, as with a digest nobody asked for in words.
type Strange struct {
	Model    string `yaml:"model"`
	Effort   string `yaml:"effort"`
	Language string `yaml:"language"`
}

// Digest is one that kamar serve has Strange write on its own: what to tell, in the user's words, and when, either
// at a time of day on some days of the week, every day when Days is empty, or every so often.
type Digest struct {
	Name  string   `yaml:"name"`
	Ask   string   `yaml:"ask"`
	At    string   `yaml:"at"`
	Days  []string `yaml:"days"`
	Every string   `yaml:"every"`
}

// Weekdays are the names Days takes.
var Weekdays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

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
	names := map[string]bool{}
	for i, d := range c.Digests {
		if err := d.check(); err != nil {
			return c, fmt.Errorf("%s: digest %d: %w", path, i+1, err)
		}
		if names[d.Name] {
			return c, fmt.Errorf("%s: two digests are named %q", path, d.Name)
		}
		names[d.Name] = true
	}
	return c, nil
}

func (d Digest) check() error {
	switch {
	case strings.TrimSpace(d.Name) == "":
		return errors.New("it has no name")
	case (d.At == "") == (d.Every == ""):
		return errors.New(`give it either "at", a time of day such as "09:00", or "every", such as "4h"`)
	case d.Every != "" && len(d.Days) > 0:
		return errors.New(`"days" goes with "at", not with "every"`)
	}
	if d.At != "" {
		if _, err := time.Parse("15:04", d.At); err != nil {
			return fmt.Errorf("at %q: write a time of day as 09:00", d.At)
		}
	}
	for _, day := range d.Days {
		if !slices.Contains(Weekdays, strings.ToLower(day)) {
			return fmt.Errorf("day %q: write days as %s", day, strings.Join(Weekdays, ", "))
		}
	}
	if d.Every != "" {
		every, err := time.ParseDuration(d.Every)
		if err != nil || every < 15*time.Minute {
			return fmt.Errorf("every %q: write a duration of at least 15m, such as 4h", d.Every)
		}
	}
	return nil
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
