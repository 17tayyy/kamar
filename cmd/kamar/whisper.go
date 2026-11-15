package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/voice"
)

func newWhisperCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "whisper [--port 8178] [--model large-v3-turbo]",
		Short: "Transcribe speech on this machine, for talking to Strange",
		Long: "Serve OpenAI's transcription API on localhost with faster-whisper, on the GPU when there is one, so that\n" +
			"what you say to Strange never leaves the machine. It needs uv, which brings the rest the first time.\n" +
			"kamar serve runs it itself when the voice settings say so.",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			uv, err := exec.LookPath("uv")
			if err != nil {
				return errors.New("kamar whisper needs uv: install it from https://docs.astral.sh/uv/")
			}
			dir, err := os.UserCacheDir()
			if err != nil {
				return err
			}
			script := filepath.Join(dir, "kamar", "whisper.py")
			if err := os.MkdirAll(filepath.Dir(script), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(script, voice.Whisper, 0o600); err != nil {
				return err
			}
			argv := append([]string{"uv", "run", "--quiet", "--script", script}, args...)
			if err := syscall.Exec(uv, argv, os.Environ()); err != nil {
				return fmt.Errorf("running %s: %w", uv, err)
			}
			return nil
		},
	}
}

// localVoice is the voice settings that run kamar whisper with this binary.
func localVoice() (url, command string) {
	exe, err := os.Executable()
	if err != nil {
		exe = "kamar"
	}
	return voice.LocalURL, fmt.Sprintf("%q whisper --port 8178", exe)
}
