package attest

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"strings"
	"time"

	"github.com/AletheiaResearch/mnemosyne/internal/card"
	"github.com/AletheiaResearch/mnemosyne/internal/redact"
	"github.com/AletheiaResearch/mnemosyne/internal/schema"
)

type NameScan struct {
	Skipped  bool     `json:"skipped"`
	FullName string   `json:"full_name,omitempty"`
	Count    int      `json:"count"`
	Examples []string `json:"examples,omitempty"`
}

type Report struct {
	FilePath          string          `json:"file_path"`
	Summary           card.Summary    `json:"summary"`
	NameScan          NameScan        `json:"name_scan"`
	Findings          redact.Findings `json:"findings"`
	ManualSampleCount int             `json:"manual_sample_count"`
}

type byteCounter struct {
	n int64
}

func (c *byteCounter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return len(p), nil
}

func ScanFile(path string, fullName string, skipName bool) (Report, error) {
	report, _, _, err := scanFileWithDigest(path, fullName, skipName)
	return report, err
}

func scanFileWithDigest(path, fullName string, skipName bool) (Report, int64, string, error) {
	file, err := os.Open(path)
	if err != nil {
		return Report{}, 0, "", err
	}
	defer file.Close()

	// Build the full redaction pipeline so the safety scan sees
	// provider-prefixed secrets (phx_/phc_/phs_, AWS keys, etc.) the
	// regex detector alone would miss. VerifySecrets stays off — this is
	// a local-only safety check and must not touch the network.
	pipeline, err := redact.New(redact.Options{})
	if err != nil {
		return Report{}, 0, "", err
	}

	hasher := sha256.New()
	var counter byteCounter
	reader := io.TeeReader(file, io.MultiWriter(hasher, &counter))

	summarizer := card.NewSummarizer()
	findings := redact.Findings{}
	nameScan := NameScan{Skipped: skipName, FullName: fullName}
	lowerName := strings.ToLower(fullName)

	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64*1024), schema.MaxJSONLineBytes)
	for scanner.Scan() {
		raw := scanner.Bytes()
		summarizer.AddLine(raw)

		line := string(raw)
		if !skipName && fullName != "" && strings.Contains(strings.ToLower(line), lowerName) {
			nameScan.Count++
			if len(nameScan.Examples) < 5 {
				nameScan.Examples = append(nameScan.Examples, excerpt(line))
			}
		}

		pipeline.ScanText(line, &findings)
		if len(findings.HighEntropy) > 15 {
			findings.HighEntropy = findings.HighEntropy[:15]
		}
	}
	if err := scanner.Err(); err != nil {
		return Report{}, 0, "", err
	}
	if _, err := io.Copy(io.Discard, reader); err != nil {
		return Report{}, 0, "", err
	}

	return Report{
		FilePath: path,
		Summary:  summarizer.Summary(),
		NameScan: nameScan,
		Findings: findings,
	}, counter.n, "sha256:" + hex.EncodeToString(hasher.Sum(nil)), nil
}

func excerpt(input string) string {
	if len(input) <= 160 {
		return input
	}
	return input[:157] + "..."
}

// FileSHA256 computes the "sha256:<hex>" digest of the file at path.
func FileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(sum.Sum(nil)), nil
}

func DetectFileChange(path string, size int64, attestedAt string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return true
	}
	if size > 0 && info.Size() != size {
		return true
	}
	if attestedAt != "" {
		if ts, err := time.Parse(time.RFC3339Nano, attestedAt); err == nil && info.ModTime().After(ts) {
			return true
		}
	}
	return false
}

// DetectFileChangeWithHash reports whether path differs from the attested file.
// When expectedSHA256 is populated, the file's current SHA-256 digest is
// compared against expectedSHA256 (catching same-size / same-mtime rewrites);
// when expectedSHA256 is empty (older configs), it falls back to DetectFileChange.
func DetectFileChangeWithHash(path string, size int64, attestedAt, expectedSHA256 string) bool {
	if expectedSHA256 != "" {
		info, err := os.Stat(path)
		if err != nil {
			return true
		}
		if size > 0 && info.Size() != size {
			return true
		}
		actual, err := FileSHA256(path)
		if err != nil {
			return true
		}
		return actual != expectedSHA256
	}
	return DetectFileChange(path, size, attestedAt)
}
