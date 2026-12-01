package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AletheiaResearch/mnemosyne/internal/config"
	"github.com/AletheiaResearch/mnemosyne/internal/redact"
	"github.com/AletheiaResearch/mnemosyne/internal/schema"
	"github.com/AletheiaResearch/mnemosyne/internal/source"
)

func TestResolveExtractScope(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		scopeFlag   string
		originScope string
		includeAll  bool
		want        string
	}{
		{
			name:      "explicit scope flag wins over everything",
			scopeFlag: "codex",
			want:      "codex",
		},
		{
			name:        "explicit scope flag beats configured origin",
			scopeFlag:   "codex",
			originScope: "cursor",
			want:        "codex",
		},
		{
			name:        "explicit scope flag beats include-all",
			scopeFlag:   "codex",
			originScope: "cursor",
			includeAll:  true,
			want:        "codex",
		},
		{
			// Regression: before the fix, a configured origin_scope
			// collapsed the --include-all override back to the narrow
			// scope, silently producing incomplete exports.
			name:        "include-all overrides configured origin scope",
			originScope: "codex",
			includeAll:  true,
			want:        "all",
		},
		{
			name:       "include-all with no configured scope",
			includeAll: true,
			want:       "all",
		},
		{
			name:        "configured origin scope used when no flags",
			originScope: "codex",
			want:        "codex",
		},
		{
			name:        "whitespace-only scope flag is treated as unset",
			scopeFlag:   "   ",
			originScope: "codex",
			want:        "codex",
		},
		{
			name: "no inputs returns empty (caller should error)",
			want: "",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := resolveExtractScope(tc.scopeFlag, tc.originScope, tc.includeAll)
			if got != tc.want {
				t.Fatalf("resolveExtractScope(%q, %q, %v) = %q, want %q",
					tc.scopeFlag, tc.originScope, tc.includeAll, got, tc.want)
			}
		})
	}
}

type stubSource struct {
	name    string
	records []schema.Record
}

func (s stubSource) Name() string { return s.name }
func (s stubSource) Discover(context.Context) ([]source.Grouping, error) {
	return []source.Grouping{{ID: "g1", DisplayLabel: s.name + ":demo"}}, nil
}
func (s stubSource) Extract(_ context.Context, _ source.Grouping, _ source.ExtractionContext, emit func(schema.Record) error) error {
	for _, rec := range s.records {
		if err := emit(rec); err != nil {
			return err
		}
	}
	return nil
}

// Regression test: when --no-reasoning is set and a source emits a
// reasoning-only assistant turn (e.g. a standalone thinking bubble), clearing
// Reasoning without dropping the now-empty turn caused schema.ValidateRecord
// to reject and silently skip the entire record.
func TestRunExtractionNoReasoningDropsReasoningOnlyTurns(t *testing.T) {
	t.Parallel()

	src := stubSource{
		name: "stub",
		records: []schema.Record{
			{
				RecordID: "rec-reasoning-only",
				Origin:   "stub",
				Grouping: "stub:demo",
				Model:    "test-model",
				Turns: []schema.Turn{
					{Role: "user", Text: "solve this"},
					{Role: "assistant", Reasoning: "internal chain of thought only"},
					{
						Role:      "assistant",
						Reasoning: "more thought",
						Text:      "final answer",
						ToolCalls: []schema.ToolCall{{Tool: "read"}},
					},
				},
				Usage: schema.Usage{
					UserTurns:      1,
					AssistantTurns: 2,
					ToolCalls:      1,
					InputTokens:    10,
					OutputTokens:   20,
				},
			},
		},
	}

	pipeline, err := redact.New(redact.Options{})
	if err != nil {
		t.Fatalf("redact.New: %v", err)
	}

	var out bytes.Buffer
	writer := bufio.NewWriter(&out)
	summary := extractSummary{
		PerModel:    make(map[string]breakdown),
		PerGrouping: make(map[string]breakdown),
	}
	err = runExtraction(context.Background(), runExtractionArgs{
		rt: &runtime{
			logger: newLogger(false),
			stdout: &bytes.Buffer{},
			stderr: &bytes.Buffer{},
		},
		selections: []sourceSelection{
			{src: src, grouping: source.Grouping{ID: "g1", DisplayLabel: "stub:demo"}},
		},
		pipeline:                 pipeline,
		suppressReasoning:        true,
		writer:                   writer,
		summary:                  &summary,
		seenRecordIDs:            make(map[string]struct{}),
		seenVerifiedFingerprints: make(map[string]struct{}),
		addWarning:               func(string) {},
	})
	if err != nil {
		t.Fatalf("runExtraction: %v", err)
	}
	if err := writer.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}

	if summary.RecordCount != 1 || summary.SkippedRecords != 0 {
		t.Fatalf("summary counts = (records=%d, skipped=%d), want (1, 0)", summary.RecordCount, summary.SkippedRecords)
	}

	line := strings.TrimSpace(out.String())
	var got schema.Record
	if err := json.Unmarshal([]byte(line), &got); err != nil {
		t.Fatalf("unmarshal record: %v", err)
	}
	if err := schema.ValidateRecord(got); err != nil {
		t.Fatalf("emitted record failed validation: %v", err)
	}
	if len(got.Turns) != 2 {
		t.Fatalf("len(Turns) = %d, want 2 (reasoning-only turn should be dropped): %+v", len(got.Turns), got.Turns)
	}
	for i, turn := range got.Turns {
		if turn.Reasoning != "" {
			t.Errorf("turn %d still has reasoning %q", i, turn.Reasoning)
		}
	}
	if got.Usage.UserTurns != 1 || got.Usage.AssistantTurns != 1 || got.Usage.ToolCalls != 1 {
		t.Errorf("Usage = %+v, want UserTurns=1 AssistantTurns=1 ToolCalls=1", got.Usage)
	}
	if got.Usage.InputTokens != 10 || got.Usage.OutputTokens != 20 {
		t.Errorf("token counts mutated: %+v", got.Usage)
	}
}

func TestExtractAtomicOutputPreservesExistingOnFailure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	projDir := filepath.Join(home, ".claude", "projects", "demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "session.jsonl"), []byte(extractIsolateClaudecode), 0o644); err != nil {
		t.Fatalf("write session: %v", err)
	}

	outDir := t.TempDir()
	outPath := filepath.Join(outDir, "canonical.jsonl")
	const sentinel = "previous-good-export\n"
	if err := os.WriteFile(outPath, []byte(sentinel), 0o644); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}

	// Block isolate staging so runExtraction fails mid-stream.
	stagingDir := filepath.Join(outDir, "isolate")
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		t.Fatalf("mkdir staging: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stagingDir, "claudecode"), []byte("blocker"), 0o644); err != nil {
		t.Fatalf("plant blocker: %v", err)
	}

	rt := &runtime{
		configPath: filepath.Join(t.TempDir(), "config.json"),
		logger:     newLogger(false),
		stdout:     &bytes.Buffer{},
		stderr:     &bytes.Buffer{},
	}
	if _, err := runExtract(t, rt,
		"--scope", "claudecode",
		"--include-all",
		"--output", outPath,
		"--isolate",
	); err == nil {
		t.Fatal("expected extract to fail")
	}

	got, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	if string(got) != sentinel {
		t.Fatalf("existing output was overwritten on failed extract: got %q, want %q", string(got), sentinel)
	}

	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".mnemosyne-") {
			t.Errorf("leftover temp file after failed extract: %s", entry.Name())
		}
	}
}

func TestExtractReturnsSaveConfigError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	projDir := filepath.Join(home, ".claude", "projects", "demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "session.jsonl"), []byte(extractIsolateClaudecode), 0o644); err != nil {
		t.Fatalf("write session: %v", err)
	}

	// Create an existing config file inside a read-only directory so
	// config.Load succeeds but config.Save cannot create its temp file.
	cfgDir := filepath.Join(t.TempDir(), "ro-cfg")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatalf("mkdir cfgDir: %v", err)
	}
	cfgPath := filepath.Join(cfgDir, "config.json")
	if err := os.WriteFile(cfgPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := os.Chmod(cfgDir, 0o555); err != nil {
		t.Fatalf("chmod cfgDir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(cfgDir, 0o755) })
	if probe, err := os.CreateTemp(cfgDir, "probe-*"); err == nil {
		probeName := probe.Name()
		_ = probe.Close()
		_ = os.Remove(probeName)
		t.Skip("directory stays writable after chmod 0o555; cannot force save failure")
	}

	outPath := filepath.Join(t.TempDir(), "canonical.jsonl")
	rt := &runtime{
		configPath: cfgPath,
		logger:     newLogger(false),
		stdout:     &bytes.Buffer{},
		stderr:     &bytes.Buffer{},
	}
	if _, err := runExtract(t, rt,
		"--scope", "claudecode",
		"--include-all",
		"--output", outPath,
	); err == nil {
		t.Fatal("expected extract to return error when saving config fails")
	}
}

func TestExtractOutputPermissions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	projDir := filepath.Join(home, ".claude", "projects", "demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "session.jsonl"), []byte(extractIsolateClaudecode), 0o644); err != nil {
		t.Fatalf("write session: %v", err)
	}

	t.Run("new output file stays private at mode 0600", func(t *testing.T) {
		outPath := filepath.Join(t.TempDir(), "canonical.jsonl")
		rt := &runtime{
			configPath: filepath.Join(t.TempDir(), "config.json"),
			logger:     newLogger(false),
			stdout:     &bytes.Buffer{},
			stderr:     &bytes.Buffer{},
		}
		if _, err := runExtract(t, rt,
			"--scope", "claudecode",
			"--include-all",
			"--output", outPath,
		); err != nil {
			t.Fatalf("extract: %v", err)
		}
		info, err := os.Stat(outPath)
		if err != nil {
			t.Fatalf("stat output: %v", err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("new output file mode = %04o, want 0600", got)
		}
	})

	t.Run("overwriting existing 0640 file preserves mode 0640", func(t *testing.T) {
		outPath := filepath.Join(t.TempDir(), "canonical.jsonl")
		if err := os.WriteFile(outPath, []byte("old\n"), 0o640); err != nil {
			t.Fatalf("write existing: %v", err)
		}
		if err := os.Chmod(outPath, 0o640); err != nil {
			t.Fatalf("chmod existing: %v", err)
		}
		rt := &runtime{
			configPath: filepath.Join(t.TempDir(), "config.json"),
			logger:     newLogger(false),
			stdout:     &bytes.Buffer{},
			stderr:     &bytes.Buffer{},
		}
		if _, err := runExtract(t, rt,
			"--scope", "claudecode",
			"--include-all",
			"--output", outPath,
		); err != nil {
			t.Fatalf("extract: %v", err)
		}
		info, err := os.Stat(outPath)
		if err != nil {
			t.Fatalf("stat output: %v", err)
		}
		if got := info.Mode().Perm(); got != 0o640 {
			t.Fatalf("overwritten output file mode = %04o, want 0640", got)
		}
	})
}

func TestExtractCanceledPreservesOutputAndLastAttest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	projDir := filepath.Join(home, ".claude", "projects", "demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "session.jsonl"), []byte(extractIsolateClaudecode), 0o644); err != nil {
		t.Fatalf("write session: %v", err)
	}

	outDir := t.TempDir()
	outPath := filepath.Join(outDir, "canonical.jsonl")
	const sentinel = "existing-attested-export\n"
	if err := os.WriteFile(outPath, []byte(sentinel), 0o644); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Default()
	cfg.PhaseMarker = config.PhaseCleared
	cfg.LastAttest = &config.LastAttest{
		Timestamp:  "2026-04-17T10:10:00Z",
		FilePath:   outPath,
		FileSize:   int64(len(sentinel)),
		FileSHA256: "sha256:deadbeef",
	}
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	rt := &runtime{
		configPath: cfgPath,
		logger:     newLogger(false),
		stdout:     &bytes.Buffer{},
		stderr:     &bytes.Buffer{},
	}
	cmd := newExtractCommand(rt)
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{
		"--scope", "claudecode",
		"--include-all",
		"--output", outPath,
	})
	err := cmd.ExecuteContext(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}

	gotOut, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	if string(gotOut) != sentinel {
		t.Fatalf("output was overwritten on canceled extract: got %q, want %q", string(gotOut), sentinel)
	}

	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if loaded.LastAttest == nil || loaded.LastAttest.FileSHA256 != "sha256:deadbeef" {
		t.Fatalf("LastAttest was lost on canceled extract: %+v", loaded.LastAttest)
	}
	if loaded.PhaseMarker != config.PhaseCleared {
		t.Fatalf("PhaseMarker = %q, want %q", loaded.PhaseMarker, config.PhaseCleared)
	}
}

type cancelingSource struct {
	name   string
	cancel context.CancelFunc
}

func (s cancelingSource) Name() string { return s.name }
func (s cancelingSource) Discover(context.Context) ([]source.Grouping, error) {
	return []source.Grouping{{ID: "g1", DisplayLabel: s.name + ":demo"}}, nil
}
func (s cancelingSource) Extract(ctx context.Context, _ source.Grouping, _ source.ExtractionContext, _ func(schema.Record) error) error {
	s.cancel()
	return ctx.Err()
}

func TestRunExtractionReturnsParentContextErrOnCancellation(t *testing.T) {
	t.Parallel()

	pipeline, err := redact.New(redact.Options{})
	if err != nil {
		t.Fatalf("redact.New: %v", err)
	}

	newArgs := func(src source.Source) runExtractionArgs {
		var out bytes.Buffer
		return runExtractionArgs{
			rt: &runtime{
				logger: newLogger(false),
				stdout: &bytes.Buffer{},
				stderr: &bytes.Buffer{},
			},
			selections: []sourceSelection{
				{src: src, grouping: source.Grouping{ID: "g1", DisplayLabel: src.Name() + ":demo"}},
			},
			pipeline:                 pipeline,
			writer:                   bufio.NewWriter(&out),
			summary:                  &extractSummary{PerModel: map[string]breakdown{}, PerGrouping: map[string]breakdown{}},
			seenRecordIDs:            map[string]struct{}{},
			seenVerifiedFingerprints: map[string]struct{}{},
			addWarning:               func(string) {},
		}
	}

	t.Run("canceled before first bucket", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := runExtraction(ctx, newArgs(stubSource{name: "stub"}))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	})

	t.Run("canceled mid-bucket", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		err := runExtraction(ctx, newArgs(cancelingSource{name: "stub", cancel: cancel}))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	})
}
