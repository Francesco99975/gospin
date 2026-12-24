package helpers

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Severity is a structured severity "enum".
type Severity struct {
	PANIC SeverityType
	ERROR SeverityType
	WARN  SeverityType
	INFO  SeverityType
	DEBUG SeverityType
}

// SeverityType defines the type for severity levels.
type SeverityType string

// SeverityLevels holds the severity constants.
var SeverityLevels = &Severity{
	PANIC: "PANIC",
	ERROR: "ERROR",
	WARN:  "WARN",
	INFO:  "INFO",
	DEBUG: "DEBUG",
}

// ErrReporterClosed is returned by Report after Close.
var ErrReporterClosed = errors.New("reporter is closed")

// Keeps every entry on one line, so a message cannot forge entries.
var lineBreaks = strings.NewReplacer("\r", `\r`, "\n", `\n`)

type Reporter struct {
	lock     sync.Mutex
	filePath string
	file     *os.File
	closed   bool
}

func NewReporter(filePath string) (*Reporter, error) {
	filePath = filepath.Clean(filePath)
	if err := os.MkdirAll(filepath.Dir(filePath), 0o750); err != nil {
		return nil, fmt.Errorf("creating report directory: %w", err)
	}

	file, err := os.OpenFile(filePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, fmt.Errorf("opening report file: %w", err)
	}

	return &Reporter{filePath: filePath, file: file}, nil
}

// Report writes a log entry to the file.
func (r *Reporter) Report(level SeverityType, message string) error {
	message = lineBreaks.Replace(message)

	r.lock.Lock()
	defer r.lock.Unlock()

	if r.closed {
		return ErrReporterClosed
	}
	// Stamped under the lock so entries are written in timestamp order.
	_, err := fmt.Fprintf(r.file, "%s [%s] %s\n", time.Now().Format("2006-01-02 15:04:05"), level, message)
	return err
}

// Close closes the report file. It is safe to call more than once.
func (r *Reporter) Close() error {
	r.lock.Lock()
	defer r.lock.Unlock()

	if r.closed {
		return nil
	}
	r.closed = true
	return r.file.Close()
}

// Cleanup removes files older than maxAge from the report directory. Only
// regular files with the same extension as the active report file are removed,
// and the active file is never touched.
func (r *Reporter) Cleanup(maxAge time.Duration) error {
	if maxAge <= 0 {
		return fmt.Errorf("maxAge must be positive, got %s", maxAge)
	}
	ext := filepath.Ext(r.filePath)
	if ext == "" {
		return errors.New("cleanup needs a report file with an extension")
	}

	dir := filepath.Dir(r.filePath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("reading report directory: %w", err)
	}

	var errs []error
	for _, entry := range entries {
		if !entry.Type().IsRegular() || filepath.Ext(entry.Name()) != ext || entry.Name() == filepath.Base(r.filePath) {
			continue
		}
		info, err := entry.Info()
		if err == nil && time.Since(info.ModTime()) > maxAge {
			err = os.Remove(filepath.Join(dir, entry.Name()))
		}
		// A file that already disappeared is not a failure.
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
