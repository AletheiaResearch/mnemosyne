package cli

import (
	"encoding/json"
	"errors"
	"os"
)

func marshalPretty(value any) ([]byte, error) {
	return json.MarshalIndent(value, "", "  ")
}

func targetFileMode(dest string) (os.FileMode, error) {
	info, err := os.Stat(dest)
	if err == nil {
		return info.Mode().Perm(), nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return 0o644, nil
	}
	return 0, err
}

// commitTempFile applies dest's existing permissions (or 0644 when creating a
// new file) to tmpFile, syncs, closes, and atomically renames it into place.
// On any error, tmpFile is closed (if still open) and removed.
func commitTempFile(tmpFile *os.File, dest string) error {
	tmpPath := tmpFile.Name()
	closed := false
	cleanup := func() {
		if !closed {
			_ = tmpFile.Close()
		}
		_ = os.Remove(tmpPath)
	}

	mode, err := targetFileMode(dest)
	if err != nil {
		cleanup()
		return err
	}
	if err := tmpFile.Chmod(mode); err != nil {
		cleanup()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		cleanup()
		return err
	}
	closed = true
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, dest); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
