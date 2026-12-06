package githubsummary

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

const jobSummaryLimit = 1 << 20

// AppendJobSummary appends a finished Markdown report to the current step's file.
func AppendJobSummary(path string, report []byte) (err error) {
	if path == "" {
		return errors.New("GITHUB_STEP_SUMMARY is not set")
	}

	var existingSize int64
	info, err := os.Stat(path)
	switch {
	case err == nil:
		if !info.Mode().IsRegular() {
			return errors.New("GitHub Job Summary destination must be a regular file")
		}
		existingSize = info.Size()
	case !errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("inspect GitHub Job Summary: %w", err)
	}
	limitError := errors.New("the Dashboard review would exceed the 1 MiB GitHub Job Summary limit")
	if int64(len(report)) > jobSummaryLimit-existingSize {
		return limitError
	}

	file, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("open GitHub Job Summary: %w", err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close GitHub Job Summary: %w", closeErr))
		}
	}()

	var separator string
	if existingSize > 0 {
		var tail [3]byte
		n := min(existingSize, int64(len(tail)))
		if _, err := file.ReadAt(tail[:n], existingSize-n); err != nil {
			return fmt.Errorf("read GitHub Job Summary: %w", err)
		}
		suffix := string(tail[:n])
		switch {
		case strings.HasSuffix(suffix, "\n\n"), strings.HasSuffix(suffix, "\n\r\n"):
		case strings.HasSuffix(suffix, "\n"):
			separator = "\n"
		default:
			separator = "\n\n"
		}
	}

	if int64(len(report)+len(separator)) > jobSummaryLimit-existingSize {
		return limitError
	}
	if _, err := file.Write(append([]byte(separator), report...)); err != nil {
		return fmt.Errorf("append GitHub Job Summary: %w", err)
	}
	return nil
}
