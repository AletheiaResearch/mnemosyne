package attest

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDetectFileChangeHandlesNanosecondAttestTimestamp(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "export.jsonl")
	if err := os.WriteFile(path, []byte("{\"record_id\":\"rec-1\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	modTime := time.Date(2026, 4, 17, 12, 0, 0, 123456789, time.UTC)
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if DetectFileChange(path, info.Size(), modTime.Format(time.RFC3339Nano)) {
		t.Fatal("expected unchanged file when attestation timestamp includes nanoseconds")
	}
}

// TestScanFileCoversTrufflehogDetectors guards the safety scan against
// the regex-only regression: a leaked PostHog personal key (handled by
// a trufflehog scanner, not the legacy regex set) must show up as a
// token hit so LastAttest.BuiltInFindings stays truthful.
func TestScanFileCoversTrufflehogDetectors(t *testing.T) {
	t.Parallel()

	// Assembled at runtime so the bare literal never appears in source.
	phxKey := "phx" + "_abcdefghijklmnopqrstuvwxyz0123456789"

	path := filepath.Join(t.TempDir(), "export.jsonl")
	line := `{"record_id":"rec-1","text":"Authorization: Bearer ` + phxKey + `"}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := ScanFile(path, "", true)
	if err != nil {
		t.Fatalf("ScanFile: %v", err)
	}
	if report.Findings.TokenCount == 0 {
		t.Fatalf("expected attestation scan to flag a phx_ key via trufflehog, got findings=%+v",
			report.Findings)
	}
}

func TestScanFileDedupsIdenticalSecretsAcrossLines(t *testing.T) {
	t.Parallel()

	// Assembled at runtime so no bare key literal lives in source.
	token := "ghp" + "_abcdefghijklmnopqrstuvwxyz0123456789"
	path := filepath.Join(t.TempDir(), "export.jsonl")
	content := `{"record_id":"rec-1","text":"token ` + token + `"}` + "\n" +
		`{"record_id":"rec-2","text":"same token ` + token + `"}` + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := ScanFile(path, "", true)
	if err != nil {
		t.Fatalf("ScanFile: %v", err)
	}
	if report.Findings.TokenCount != 1 {
		t.Fatalf("TokenCount = %d, want 1 (identical secret across lines must be deduped); findings=%+v",
			report.Findings.TokenCount, report.Findings)
	}
}

func TestDetectFileChangeWithHashCatchesSameSizeSameMtimeTamper(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "export.jsonl")
	original := []byte(`{"record_id":"rec-1","text":"aaaa"}` + "\n")
	tampered := []byte(`{"record_id":"rec-1","text":"bbbb"}` + "\n")
	if len(original) != len(tampered) {
		t.Fatalf("test setup: lengths differ (%d vs %d)", len(original), len(tampered))
	}
	if err := os.WriteFile(path, original, 0o644); err != nil {
		t.Fatal(err)
	}
	fixedTime := time.Date(2026, 4, 17, 12, 0, 0, 123456789, time.UTC)
	if err := os.Chtimes(path, fixedTime, fixedTime); err != nil {
		t.Fatal(err)
	}

	_, _, _, lastAttest, err := BuildRecords(
		path,
		"",
		true,
		"I declined to supply my full name and skipped the full-name scan before attestation.",
		"I reviewed for company and project references and found none requiring added redactions.",
		"I performed a manual review of 20 records from the export and confirmed redactions.",
	)
	if err != nil {
		t.Fatalf("BuildRecords: %v", err)
	}
	if lastAttest.FileSHA256 == "" {
		t.Fatal("expected BuildRecords to populate LastAttest.FileSHA256")
	}

	// Unchanged file must pass.
	if DetectFileChangeWithHash(path, lastAttest.FileSize, lastAttest.Timestamp, lastAttest.FileSHA256) {
		t.Fatal("expected unchanged file to report changed=false")
	}

	// Rewrite to exact same size and restore the exact same mtime.
	if err := os.WriteFile(path, tampered, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, fixedTime, fixedTime); err != nil {
		t.Fatal(err)
	}

	// Legacy size/mtime check cannot see this tamper, proving the test setup is meaningful.
	if DetectFileChange(path, lastAttest.FileSize, lastAttest.Timestamp) {
		t.Fatal("test setup: expected legacy DetectFileChange to miss same-size same-mtime tamper")
	}
	// SHA-256 check must catch it.
	if !DetectFileChangeWithHash(path, lastAttest.FileSize, lastAttest.Timestamp, lastAttest.FileSHA256) {
		t.Fatal("expected DetectFileChangeWithHash to catch same-size same-mtime tamper")
	}
}

func TestBuildRecordsSinglePassMetadataAndChangeDetection(t *testing.T) {
	t.Parallel()

	// Assembled at runtime so the bare literal never appears in source.
	token := "ghp" + "_abcdefghijklmnopqrstuvwxyz0123456789"
	path := filepath.Join(t.TempDir(), "export.jsonl")
	original := []byte(
		`{"record_id":"rec-1","origin":"codex","grouping":"codex:demo","model":"gpt-5","usage":{"input_tokens":10,"output_tokens":5},"turns":[{"role":"user","text":"hello Jane Doe"}]}` + "\n" +
			"\n" +
			`{"record_id":"rec-2","origin":"codex","grouping":"codex:demo","model":"gpt-5","usage":{"input_tokens":20,"output_tokens":8},"turns":[{"role":"assistant","text":"token ` + token + `"}]}` + "\n",
	)
	if err := os.WriteFile(path, original, 0o644); err != nil {
		t.Fatal(err)
	}

	sum := sha256.Sum256(original)
	wantSHA := "sha256:" + hex.EncodeToString(sum[:])

	report, _, _, lastAttest, err := BuildRecords(
		path,
		"Jane Doe",
		false,
		"I ran the full-name scan for Jane Doe and confirmed all matches are intentional.",
		"I reviewed for company and project references and found none requiring added redactions.",
		"I performed a manual review of 20 records from the export and confirmed redactions.",
	)
	if err != nil {
		t.Fatalf("BuildRecords: %v", err)
	}
	if lastAttest.FileSize != int64(len(original)) {
		t.Fatalf("LastAttest.FileSize = %d, want %d", lastAttest.FileSize, len(original))
	}
	if lastAttest.FileSHA256 != wantSHA {
		t.Fatalf("LastAttest.FileSHA256 = %q, want %q", lastAttest.FileSHA256, wantSHA)
	}
	if report.Summary.RecordCount != 2 {
		t.Fatalf("Summary.RecordCount = %d, want 2", report.Summary.RecordCount)
	}
	if report.Summary.InputTokens != 30 || report.Summary.OutputTokens != 13 {
		t.Fatalf("Summary tokens = (%d, %d), want (30, 13)", report.Summary.InputTokens, report.Summary.OutputTokens)
	}
	if report.NameScan.Count != 1 || lastAttest.FullNameMatches != 1 {
		t.Fatalf("NameScan.Count=%d LastAttest.FullNameMatches=%d, want 1", report.NameScan.Count, lastAttest.FullNameMatches)
	}
	if report.Findings.TokenCount != 1 || !lastAttest.BuiltInFindings {
		t.Fatalf("expected 1 token finding and BuiltInFindings=true, got findings=%+v builtIn=%v", report.Findings, lastAttest.BuiltInFindings)
	}

	if DetectFileChangeWithHash(path, lastAttest.FileSize, lastAttest.Timestamp, lastAttest.FileSHA256) {
		t.Fatal("expected DetectFileChangeWithHash to report unchanged immediately after BuildRecords")
	}

	// Same-size rewrite must be detected immediately.
	rewritten := append([]byte(nil), original...)
	rewritten[len(rewritten)-4] = 'Z'
	if len(rewritten) != len(original) {
		t.Fatalf("test setup: rewritten length %d != original %d", len(rewritten), len(original))
	}
	if err := os.WriteFile(path, rewritten, 0o644); err != nil {
		t.Fatal(err)
	}
	if !DetectFileChangeWithHash(path, lastAttest.FileSize, lastAttest.Timestamp, lastAttest.FileSHA256) {
		t.Fatal("expected DetectFileChangeWithHash to report changed after same-size rewrite")
	}
}
