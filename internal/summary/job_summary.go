package summary

import (
	"errors"
	"fmt"
	"os"
)

const jobSummaryLimit = 1 << 20

// AppendJobSummary appends a finished Markdown report to the current step's file.
func AppendJobSummary(path string, report []byte) error {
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
	if int64(len(report)) > jobSummaryLimit-existingSize {
		return errors.New("the Dashboard review would exceed the 1 MiB GitHub Job Summary limit")
	}

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("open GitHub Job Summary: %w", err)
	}
	_, writeErr := file.Write(report)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("append GitHub Job Summary: %w", err)
	}
	return nil
}
