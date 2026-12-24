package helpers

import (
	"fmt"
	"os"
)

func EnsureDir(path string, perm os.FileMode) error {
	if err := os.MkdirAll(path, perm); err != nil {
		return fmt.Errorf("failed to create directory %s: %w", path, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("failed to stat directory %s: %w", path, err)
	}

	// MkdirAll is limited by the umask, so always check. Keep any special bits.
	const special = os.ModeSetuid | os.ModeSetgid | os.ModeSticky
	want := info.Mode()&special | perm&(os.ModePerm|special)
	if info.Mode()&(os.ModePerm|special) != want {
		if err := os.Chmod(path, want); err != nil {
			return fmt.Errorf("failed to correct permissions on %s: %w", path, err)
		}
	}
	return nil
}
