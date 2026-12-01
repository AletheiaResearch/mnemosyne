package cli

import (
	"encoding/json"
	"errors"
	"os"
)

func marshalPretty(value any) ([]byte, error) {
	return json.MarshalIndent(value, "", "  ")
}

// commitTempFile preserves dest's existing permissions when overwriting (leaving
// newly created files at os.CreateTemp's 0600 mode so exports stay private even
// under a restrictive umask), syncs, closes, and atomically renames tmpFile
// into place. On any error, tmpFile is closed (if still open) and removed.
func commitTempFile(tmpFile *os.File, dest string) error {
	tmpPath := tmpFile.Name()
	closed := false
	cleanup := func() {
		if !closed {
			_ = tmpFile.Close()
		}
		_ = os.Remove(tmpPath)
	}

	if info, err := os.Stat(dest); err == nil {
		if err := tmpFile.Chmod(info.Mode().Perm()); err != nil {
			cleanup()
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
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
