package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AletheiaResearch/mnemosyne/internal/config"
)

func TestSurveyCanceledPreservesPersistedPhase(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	seedPreparingConfig := func(t *testing.T) string {
		t.Helper()
		cfgPath := filepath.Join(t.TempDir(), "config.json")
		cfg := config.Default()
		cfg.PhaseMarker = config.PhasePreparing
		if err := config.Save(cfgPath, cfg); err != nil {
			t.Fatalf("save config: %v", err)
		}
		return cfgPath
	}

	t.Run("pre-canceled context", func(t *testing.T) {
		cfgPath := seedPreparingConfig(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		rt := &runtime{
			configPath: cfgPath,
			logger:     newLogger(false),
			stdout:     &bytes.Buffer{},
			stderr:     &bytes.Buffer{},
		}
		cmd := newSurveyCommand(rt)
		cmd.SetOut(rt.stdout)
		cmd.SetErr(rt.stderr)
		err := cmd.ExecuteContext(ctx)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}

		loaded, err := config.Load(cfgPath)
		if err != nil {
			t.Fatalf("load config: %v", err)
		}
		if loaded.PhaseMarker != config.PhasePreparing {
			t.Fatalf("PhaseMarker = %q, want %q (canceled survey must not overwrite phase)", loaded.PhaseMarker, config.PhasePreparing)
		}
	})

	t.Run("canceled during DetectIdentity", func(t *testing.T) {
		cfgPath := seedPreparingConfig(t)

		binDir := t.TempDir()
		startedFile := filepath.Join(binDir, "hf.started")
		shim := "#!/bin/sh\n: > \"$HF_STARTED_FILE\"\nexec sleep 30\n"
		if err := os.WriteFile(filepath.Join(binDir, "hf"), []byte(shim), 0o755); err != nil {
			t.Fatalf("write hf shim: %v", err)
		}
		t.Setenv("HF_STARTED_FILE", startedFile)
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		done := make(chan error, 1)
		go func() {
			rt := &runtime{
				configPath: cfgPath,
				logger:     newLogger(false),
				stdout:     &bytes.Buffer{},
				stderr:     &bytes.Buffer{},
			}
			cmd := newSurveyCommand(rt)
			cmd.SetOut(rt.stdout)
			cmd.SetErr(rt.stderr)
			done <- cmd.ExecuteContext(ctx)
		}()

		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(startedFile); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if _, err := os.Stat(startedFile); err != nil {
			cancel()
			t.Fatalf("hf shim did not start before deadline (err=%v)", <-done)
		}
		cancel()

		err := <-done
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}

		loaded, err := config.Load(cfgPath)
		if err != nil {
			t.Fatalf("load config: %v", err)
		}
		if loaded.PhaseMarker != config.PhasePreparing {
			t.Fatalf("PhaseMarker = %q, want %q (canceled survey must not overwrite phase)", loaded.PhaseMarker, config.PhasePreparing)
		}
	})
}
