package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory/hook"
)

func promptNotesFile() (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "prompt-notes.json"), nil
}

// promptPick is how many notes each message of the user brings to a session, from what score and how close to the
// best one: on a computer
// connected to kamar's server, as the server's kamar.yaml said when a session last started; on the rest, as this
// computer's kamar.yaml says.
func promptPick() hook.Pick {
	var p config.PromptNotes
	if _, err := loadWorker(); err == nil {
		if path, err := promptNotesFile(); err == nil {
			if data, err := os.ReadFile(path); err == nil {
				_ = json.Unmarshal(data, &p)
			}
		}
	} else if c, err := config.Load(); err == nil {
		p = c.PromptNotes
	}
	return hook.Pick{Max: p.Most(), MinScore: p.Score(), BestShare: p.Share()}
}

// keepPromptNotes keeps what the server says of the notes each message brings, for the hook of each message, which
// does not ask it.
func keepPromptNotes(p config.PromptNotes) {
	path, err := promptNotesFile()
	if err != nil {
		return
	}
	data, _ := json.Marshal(p)
	if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
		return
	}
	if os.MkdirAll(filepath.Dir(path), 0o700) == nil {
		_ = os.WriteFile(path, data, 0o600)
	}
}
