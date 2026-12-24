package helpers

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func modeOf(t *testing.T, path string) fs.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.True(t, info.IsDir())
	return info.Mode()
}

// setUmask makes permission results predictable. The umask is process-wide,
// so tests using it must not call t.Parallel.
func setUmask(t *testing.T, mask int) {
	t.Helper()
	old := syscall.Umask(mask)
	t.Cleanup(func() { syscall.Umask(old) })
}

func TestEnsureDir_CreatesNestedDirs(t *testing.T) {
	setUmask(t, 0o022)
	path := filepath.Join(t.TempDir(), "a", "b", "c")

	require.NoError(t, EnsureDir(path, 0o750))
	assert.Equal(t, fs.FileMode(0o750), modeOf(t, path).Perm())
}

// The first call and later calls must give the same permissions.
func TestEnsureDir_NewDirIgnoresUmask(t *testing.T) {
	setUmask(t, 0o077)
	path := filepath.Join(t.TempDir(), "shared")

	require.NoError(t, EnsureDir(path, 0o775))
	assert.Equal(t, fs.FileMode(0o775), modeOf(t, path).Perm())
}

func TestEnsureDir_CorrectsExistingPermissions(t *testing.T) {
	for name, tc := range map[string]struct{ from, to fs.FileMode }{
		"tighten":   {0o777, 0o700},
		"loosen":    {0o700, 0o755},
		"unchanged": {0o750, 0o750},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "d")
			require.NoError(t, os.Mkdir(path, 0o700))
			require.NoError(t, os.Chmod(path, tc.from))

			require.NoError(t, EnsureDir(path, tc.to))
			assert.Equal(t, tc.to, modeOf(t, path).Perm())
		})
	}
}

func TestEnsureDir_PreservesSetgid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "group")
	require.NoError(t, os.Mkdir(path, 0o700))
	require.NoError(t, os.Chmod(path, 0o700|os.ModeSetgid))
	if modeOf(t, path)&os.ModeSetgid == 0 {
		t.Skip("filesystem does not keep setgid")
	}

	require.NoError(t, EnsureDir(path, 0o770))
	assert.NotZero(t, modeOf(t, path)&os.ModeSetgid, "setgid was removed")
	assert.Equal(t, fs.FileMode(0o770), modeOf(t, path).Perm())
}

func TestEnsureDir_Errors(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, []byte("data"), 0o600))

	for name, path := range map[string]string{
		"path is a file":   file,
		"parent is a file": filepath.Join(file, "sub"),
		"empty path":       "",
	} {
		t.Run(name, func(t *testing.T) {
			assert.Error(t, EnsureDir(path, 0o755))
		})
	}

	info, err := os.Stat(file)
	require.NoError(t, err)
	assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm(), "file was modified")
}
