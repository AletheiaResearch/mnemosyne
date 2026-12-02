package openclaw

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AletheiaResearch/mnemosyne/internal/schema"
	"github.com/AletheiaResearch/mnemosyne/internal/source"
)

func TestExtractKeepsUnknownBucketSeparate(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	sessionDir := filepath.Join(root, "demo", "sessions")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeSession := func(name string, header map[string]any) {
		t.Helper()

		lines := []map[string]any{
			header,
			{
				"type":      "message",
				"timestamp": "2026-04-17T10:00:01Z",
				"message": map[string]any{
					"role": "user",
					"content": []map[string]any{{
						"type": "text",
						"text": "hello",
					}},
				},
			},
		}
		file, err := os.Create(filepath.Join(sessionDir, name+".jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		for _, line := range lines {
			data, err := json.Marshal(line)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.Write(append(data, '\n')); err != nil {
				t.Fatal(err)
			}
		}
	}

	writeSession("known", map[string]any{
		"type":      "session",
		"id":        "known",
		"cwd":       "/tmp/project",
		"timestamp": "2026-04-17T10:00:00Z",
	})
	writeSession("unknown", map[string]any{
		"type":      "session",
		"id":        "unknown",
		"timestamp": "2026-04-17T10:01:00Z",
	})

	src := New(root)
	var known, unknown []schema.Record

	if err := src.Extract(t.Context(), source.Grouping{
		ID:           "/tmp/project",
		DisplayLabel: "openclaw:project",
		Origin:       src.Name(),
	}, source.ExtractionContext{}, func(record schema.Record) error {
		known = append(known, record)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := src.Extract(t.Context(), source.Grouping{
		ID:           source.EstimateUnknownLabel(src.Name()),
		DisplayLabel: "openclaw:unknown",
		Origin:       src.Name(),
	}, source.ExtractionContext{}, func(record schema.Record) error {
		unknown = append(unknown, record)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if len(known) != 1 || known[0].RecordID != "known" {
		t.Fatalf("expected known grouping to emit only known session, got %+v", known)
	}
	if len(unknown) != 1 || unknown[0].RecordID != "unknown" {
		t.Fatalf("expected unknown grouping to emit only unknown session, got %+v", unknown)
	}
}

func TestDiscoverUnknownLabelNotDoublePrefixed(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	sessionDir := filepath.Join(root, "demo", "sessions")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeFile := func(name string, header map[string]any) {
		t.Helper()
		data, err := json.Marshal(header)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sessionDir, name+".jsonl"), append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeFile("known", map[string]any{"type": "session", "id": "known", "cwd": "/opt/acme/proj", "timestamp": "2026-04-17T10:00:00Z"})
	writeFile("unknown", map[string]any{"type": "session", "id": "unknown", "timestamp": "2026-04-17T10:01:00Z"})

	src := New(root)
	groupings, err := src.Discover(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(groupings) != 2 {
		t.Fatalf("expected 2 groupings, got %+v", groupings)
	}
	byID := make(map[string]source.Grouping, len(groupings))
	for _, g := range groupings {
		byID[g.ID] = g
	}
	if g, ok := byID[source.EstimateUnknownLabel("openclaw")]; !ok || g.DisplayLabel != "openclaw:unknown" {
		t.Fatalf("expected unknown grouping DisplayLabel=openclaw:unknown, got %+v", byID)
	}
	if g, ok := byID["/opt/acme/proj"]; !ok || g.DisplayLabel != "openclaw:opt/acme/proj" {
		t.Fatalf("unexpected known grouping: %+v", byID)
	}
}

func TestDiscoverAndExtractHandlesLeadingBlankAndCorruptLines(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	sessionDir := filepath.Join(root, "demo", "sessions")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}

	blankLeading := "\n" +
		`{"type":"session","id":"blank-leading","cwd":"/tmp/proj","timestamp":"2026-04-17T10:00:00Z"}` + "\n" +
		`{"type":"message","timestamp":"2026-04-17T10:00:01Z","message":{"role":"user","content":[{"type":"text","text":"hello"}]}}` + "\n"
	if err := os.WriteFile(filepath.Join(sessionDir, "blank-leading.jsonl"), []byte(blankLeading), 0o644); err != nil {
		t.Fatal(err)
	}

	corruptLeading := "{not valid json\n" +
		`{"type":"session","id":"corrupt-leading","cwd":"/tmp/proj","timestamp":"2026-04-17T10:01:00Z"}` + "\n" +
		`{"type":"message","timestamp":"2026-04-17T10:01:01Z","message":{"role":"user","content":[{"type":"text","text":"world"}]}}` + "\n"
	if err := os.WriteFile(filepath.Join(sessionDir, "corrupt-leading.jsonl"), []byte(corruptLeading), 0o644); err != nil {
		t.Fatal(err)
	}

	// A file whose first valid JSON object is not type=="session" must stay in
	// openclaw:unknown so Discover and Extract mirror parseFile's header check.
	nonSessionFirst := `{"type":"message","cwd":"/tmp/proj","timestamp":"2026-04-17T10:02:00Z"}` + "\n" +
		`{"type":"session","id":"later","cwd":"/tmp/proj","timestamp":"2026-04-17T10:02:01Z"}` + "\n"
	if err := os.WriteFile(filepath.Join(sessionDir, "non-session-first.jsonl"), []byte(nonSessionFirst), 0o644); err != nil {
		t.Fatal(err)
	}

	src := New(root)
	groupings, err := src.Discover(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]source.Grouping, len(groupings))
	for _, g := range groupings {
		byID[g.ID] = g
	}
	projGrouping, ok := byID["/tmp/proj"]
	if !ok {
		t.Fatalf("expected /tmp/proj grouping, got %+v", groupings)
	}
	if projGrouping.EstimatedRecords != 2 {
		t.Fatalf("expected /tmp/proj EstimatedRecords=2, got %+v", projGrouping)
	}
	if unknownGrouping, ok := byID[source.EstimateUnknownLabel(src.Name())]; !ok || unknownGrouping.EstimatedRecords != 1 {
		t.Fatalf("expected openclaw:unknown EstimatedRecords=1, got %+v", groupings)
	}

	var warnings []string
	var emitted []string
	err = src.Extract(t.Context(), projGrouping, source.ExtractionContext{
		Warn: func(msg string) { warnings = append(warnings, msg) },
	}, func(record schema.Record) error {
		emitted = append(emitted, record.RecordID)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("expected no warnings for /tmp/proj, got %+v", warnings)
	}
	if len(emitted) != 2 || emitted[0] != "blank-leading" || emitted[1] != "corrupt-leading" {
		t.Fatalf("expected [blank-leading corrupt-leading], got %+v", emitted)
	}
}

func TestExtractUnreadableFileWarningScopedToUnknown(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root bypasses file permissions; cannot force parseFile error")
	}
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not enforce POSIX permission bits for this fixture")
	}

	root := t.TempDir()
	sessionDir := filepath.Join(root, "demo", "sessions")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}

	good := `{"type":"session","id":"good","cwd":"/tmp/proj","timestamp":"2026-04-17T10:00:00Z"}` + "\n" +
		`{"type":"message","timestamp":"2026-04-17T10:00:01Z","message":{"role":"user","content":[{"type":"text","text":"hello"}]}}` + "\n"
	if err := os.WriteFile(filepath.Join(sessionDir, "good.jsonl"), []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}

	unreadable := filepath.Join(sessionDir, "unreadable.jsonl")
	if err := os.WriteFile(unreadable, []byte(`{"type":"session","id":"bad","cwd":"/tmp/proj"}`+"\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unreadable, 0o644) })
	if f, err := os.Open(unreadable); err == nil {
		f.Close()
		t.Skip("environment permits opening chmod 000 files; cannot force parseFile error")
	}

	src := New(root)

	var projWarnings []string
	var projRecords []schema.Record
	err := src.Extract(t.Context(), source.Grouping{
		ID:           "/tmp/proj",
		DisplayLabel: "openclaw:tmp/proj",
		Origin:       src.Name(),
	}, source.ExtractionContext{
		Warn: func(msg string) { projWarnings = append(projWarnings, msg) },
	}, func(record schema.Record) error {
		projRecords = append(projRecords, record)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(projRecords) != 1 || projRecords[0].RecordID != "good" {
		t.Fatalf("expected only good record, got %+v", projRecords)
	}
	if len(projWarnings) != 0 {
		t.Fatalf("expected no warnings when extracting /tmp/proj, got %+v", projWarnings)
	}

	assertUnknownWarning := func() {
		t.Helper()
		var warnings []string
		err := src.Extract(t.Context(), source.Grouping{
			ID:           source.EstimateUnknownLabel(src.Name()),
			DisplayLabel: "openclaw:unknown",
			Origin:       src.Name(),
		}, source.ExtractionContext{
			Warn: func(msg string) { warnings = append(warnings, msg) },
		}, func(schema.Record) error {
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, w := range warnings {
			if strings.Contains(w, "openclaw skipped") && strings.Contains(w, "unreadable.jsonl") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected 'openclaw skipped <path>' warning for unreadable.jsonl, got %+v", warnings)
		}
	}

	assertUnknownWarning()
	// Repeated extraction of openclaw:unknown must still report the warning to its caller.
	assertUnknownWarning()
}
