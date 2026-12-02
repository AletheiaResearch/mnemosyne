package attest

import (
	"time"

	"github.com/AletheiaResearch/mnemosyne/internal/config"
)

func BuildRecords(path, fullName string, skipName bool, identity, entity, manual string) (Report, *config.ReviewerStatements, *config.VerificationRecord, *config.LastAttest, error) {
	if err := ValidateStatements(fullName, skipName, identity, entity, manual); err != nil {
		return Report{}, nil, nil, nil, err
	}

	report, fileSize, fileSHA256, err := scanFileWithDigest(path, fullName, skipName)
	if err != nil {
		return Report{}, nil, nil, nil, err
	}
	report.ManualSampleCount = ParseManualSampleCount(manual)

	statements := &config.ReviewerStatements{
		IdentityScan:    identity,
		EntityInterview: entity,
		ManualReview:    manual,
	}
	verification := &config.VerificationRecord{
		FullName:           fullName,
		NameScanSkipped:    skipName,
		FullNameMatchCount: report.NameScan.Count,
		ManualSampleCount:  report.ManualSampleCount,
	}
	lastAttest := &config.LastAttest{
		Timestamp:         time.Now().UTC().Format(time.RFC3339Nano),
		FilePath:          path,
		BuiltInFindings:   !report.Findings.Empty(),
		FullName:          fullName,
		NameScanSkipped:   skipName,
		FullNameMatches:   report.NameScan.Count,
		ManualSampleCount: report.ManualSampleCount,
		FileSize:          fileSize,
		FileSHA256:        fileSHA256,
	}
	return report, statements, verification, lastAttest, nil
}
