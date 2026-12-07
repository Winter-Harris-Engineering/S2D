//go:build !windows

package cli

import "os"

// The verified file is on the same filesystem as the target. Rename replaces
// the old executable atomically, including while the old Linux process runs.
func replaceCLI(target, staged string) (bool, error) {
	return false, os.Rename(staged, target)
}
