// reporter_test.go
package helpers

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const logLayout = "2006-01-02 15:04:05"

func createFileWithModTime(tb testing.TB, path string, modTime time.Time) {
	tb.Helper()
	require.NoError(tb, os.WriteFile(path, nil, 0o644))
	require.NoError(tb, os.Chtimes(path, modTime, modTime))
}

func newTestReporter(tb testing.TB, path string) *Reporter {
	tb.Helper()
	r, err := NewReporter(path)
	require.NoError(tb, err)
	tb.Cleanup(func() { assert.NoError(tb, r.Close()) })
	return r
}

func readLines(tb testing.TB, path string) []string {
	tb.Helper()
	content, err := os.ReadFile(path)
	require.NoError(tb, err)
	if len(content) == 0 {
		return nil
	}
	require.True(tb, strings.HasSuffix(string(content), "\n"), "missing final newline")
	return strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")
}

func parseLogLine(tb testing.TB, line string) (time.Time, SeverityType, string) {
	tb.Helper()
	require.Greater(tb, len(line), len(logLayout), "line too short: %q", line)

	ts, err := time.ParseInLocation(logLayout, line[:len(logLayout)], time.Local)
	require.NoError(tb, err)

	rest, ok := strings.CutPrefix(line[len(logLayout):], " [")
	require.True(tb, ok, "missing level: %q", line)
	level, msg, ok := strings.Cut(rest, "] ")
	require.True(tb, ok, "missing message separator: %q", line)

	return ts, SeverityType(level), msg
}

// --- NewReporter ---

func TestNewReporter_CreatesNestedDirAndFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a", "b", "app.log")
	newTestReporter(t, path)
	assert.FileExists(t, path)
}

func TestNewReporter_AppendsToExistingFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "app.log")
	require.NoError(t, os.WriteFile(path, []byte("previous run\n"), 0o640))

	r := newTestReporter(t, path)
	require.NoError(t, r.Report(SeverityLevels.INFO, "new run"))

	lines := readLines(t, path)
	require.Len(t, lines, 2)
	assert.Equal(t, "previous run", lines[0])
}

func TestNewReporter_NotWorldAccessible(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permissions only")
	}
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "logs")
	path := filepath.Join(dir, "app.log")
	newTestReporter(t, path)

	// The umask may remove more bits, so only check that none were added.
	for p, max := range map[string]fs.FileMode{dir: 0o750, path: 0o640} {
		info, err := os.Stat(p)
		require.NoError(t, err)
		assert.Zero(t, info.Mode().Perm()&^max, "%s has mode %o", p, info.Mode().Perm())
	}
}

func TestNewReporter_Errors(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	require.NoError(t, os.WriteFile(blocker, nil, 0o640))

	for name, path := range map[string]string{
		"parent is a file":    filepath.Join(blocker, "app.log"),
		"path is a directory": dir,
	} {
		r, err := NewReporter(path)
		assert.Error(t, err, name)
		assert.Nil(t, r, name)
	}
}

// --- Report ---

func TestReporter_Report_Format(t *testing.T) {
	t.Parallel()
	levels := []SeverityType{
		SeverityLevels.PANIC, SeverityLevels.ERROR, SeverityLevels.WARN,
		SeverityLevels.INFO, SeverityLevels.DEBUG,
	}
	for _, level := range levels {
		t.Run(string(level), func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "app.log")
			r := newTestReporter(t, path)

			// The log has second precision.
			before := time.Now().Truncate(time.Second)
			require.NoError(t, r.Report(level, "disk at 99% [sda] è"))

			lines := readLines(t, path)
			require.Len(t, lines, 1)
			ts, gotLevel, msg := parseLogLine(t, lines[0])
			assert.Equal(t, level, gotLevel)
			assert.Equal(t, "disk at 99% [sda] è", msg)
			assert.WithinRange(t, ts, before, time.Now())
		})
	}
}

func TestReporter_Report_PreventsLogInjection(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ in, want string }{
		"LF":   {"a\n2026-01-01 00:00:00 [ERROR] forged", `a\n2026-01-01 00:00:00 [ERROR] forged`},
		"CRLF": {"a\r\nb", `a\r\nb`},
		"CR":   {"a\rb", `a\rb`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "app.log")
			r := newTestReporter(t, path)
			require.NoError(t, r.Report(SeverityLevels.INFO, tc.in))

			lines := readLines(t, path)
			require.Len(t, lines, 1)
			_, _, msg := parseLogLine(t, lines[0])
			assert.Equal(t, tc.want, msg)
		})
	}
}

func TestReporter_Report_Concurrent(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "race.log")
	r := newTestReporter(t, path)

	var wg sync.WaitGroup
	want := make([]string, 0, 100*100)
	for g := range 100 {
		for i := range 100 {
			want = append(want, fmt.Sprintf("g%d-%d", g, i))
		}
		wg.Go(func() {
			for i := range 100 {
				assert.NoError(t, r.Report(SeverityLevels.INFO, fmt.Sprintf("g%d-%d", g, i)))
			}
		})
	}
	wg.Wait()

	var got []string
	var previous time.Time
	for _, line := range readLines(t, path) {
		ts, _, msg := parseLogLine(t, line)
		assert.False(t, ts.Before(previous), "timestamps out of order")
		previous = ts
		got = append(got, msg)
	}
	// Every message exactly once, none interleaved.
	assert.ElementsMatch(t, want, got)
}

// --- Close ---

func TestReporter_Close(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "app.log")
	r := newTestReporter(t, path)

	require.NoError(t, r.Close())
	require.NoError(t, r.Close(), "second Close must be a no-op")

	assert.ErrorIs(t, r.Report(SeverityLevels.ERROR, "after close"), ErrReporterClosed)
	assert.Empty(t, readLines(t, path))
}

// --- Cleanup ---

func TestReporter_Cleanup_RemovesOnlyOldLogs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	active := filepath.Join(dir, "app.log")
	r := newTestReporter(t, active)

	old := time.Now().Add(-48 * time.Hour)
	recent := time.Now().Add(-6 * time.Hour)
	files := map[string]struct {
		modTime time.Time
		removed bool
	}{
		"old1.log":   {old, true},
		"old2.log":   {old, true},
		"keep1.log":  {recent, false},
		"keep2.log":  {recent, false},
		"data.db":    {old, false},
		"main.go":    {old, false},
		"old.log.gz": {old, false},
		"noext":      {old, false},
	}
	for name, f := range files {
		createFileWithModTime(t, filepath.Join(dir, name), f.modTime)
	}
	// An idle active log is old too, but must survive.
	require.NoError(t, os.Chtimes(active, old, old))

	require.NoError(t, r.Cleanup(24*time.Hour))

	assert.FileExists(t, active)
	for name, f := range files {
		if f.removed {
			assert.NoFileExists(t, filepath.Join(dir, name))
		} else {
			assert.FileExists(t, filepath.Join(dir, name))
		}
	}
}

func TestReporter_Cleanup_IgnoresDirectoriesAndSymlinks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := newTestReporter(t, filepath.Join(dir, "app.log"))
	old := time.Now().Add(-1000 * time.Hour)

	sub := filepath.Join(dir, "archive.log") // a directory with a matching name
	require.NoError(t, os.Mkdir(sub, 0o750))
	nested := filepath.Join(sub, "old.log")
	createFileWithModTime(t, nested, old)
	require.NoError(t, os.Chtimes(sub, old, old))

	link := filepath.Join(dir, "link.log")
	if err := os.Symlink(nested, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	// Short enough that the freshly created link also counts as old.
	time.Sleep(20 * time.Millisecond)
	require.NoError(t, r.Cleanup(time.Millisecond))

	assert.FileExists(t, nested)
	_, err := os.Lstat(link)
	assert.NoError(t, err, "symlink was removed")
}

func TestReporter_Cleanup_RelativePath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir) // no t.Parallel: changes the working directory
	r := newTestReporter(t, "app.log")

	createFileWithModTime(t, "old.log", time.Now().Add(-48*time.Hour))
	require.NoError(t, r.Cleanup(time.Hour))
	assert.NoFileExists(t, filepath.Join(dir, "old.log"))
}

func TestReporter_Cleanup_Errors(t *testing.T) {
	t.Parallel()

	t.Run("non-positive age deletes nothing", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		r := newTestReporter(t, filepath.Join(dir, "app.log"))
		old := filepath.Join(dir, "old.log")
		createFileWithModTime(t, old, time.Now().Add(-48*time.Hour))

		assert.Error(t, r.Cleanup(0))
		assert.Error(t, r.Cleanup(-time.Hour))
		assert.FileExists(t, old)
	})

	t.Run("report file without extension", func(t *testing.T) {
		t.Parallel()
		r := newTestReporter(t, filepath.Join(t.TempDir(), "app"))
		assert.Error(t, r.Cleanup(time.Hour))
	})

	t.Run("directory removed", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "logs")
		r := newTestReporter(t, filepath.Join(dir, "app.log"))
		require.NoError(t, os.RemoveAll(dir))

		err := r.Cleanup(time.Hour)
		assert.True(t, errors.Is(err, fs.ErrNotExist), "got %v", err)
	})
}

func BenchmarkReporter_Report(b *testing.B) {
	r := newTestReporter(b, filepath.Join(b.TempDir(), "bench.log"))
	b.ReportAllocs()
	for b.Loop() {
		_ = r.Report(SeverityLevels.INFO, "bench")
	}
}

func BenchmarkReporter_Report_Parallel(b *testing.B) {
	r := newTestReporter(b, filepath.Join(b.TempDir(), "bench.log"))
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = r.Report(SeverityLevels.INFO, "bench")
		}
	})
}
