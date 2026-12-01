package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// CleanSpool deletes leftover job-*.pdf files (e.g. after a reboot mid-job).
func CleanSpool(dir string) (removed int, err error) {
	matches, err := filepath.Glob(filepath.Join(dir, "job-*.pdf"))
	if err != nil {
		return 0, err
	}
	for _, m := range matches {
		if err := os.Remove(m); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return removed, err
		}
		removed++
	}
	return removed, nil
}
