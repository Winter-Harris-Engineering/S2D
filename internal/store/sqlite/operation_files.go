package sqlite

import (
	"io"
	"os"
	"path/filepath"
)

// These package-level function values keep filesystem error handling directly
// testable without requiring unsafe paths or platform-specific permission tricks.
var (
	operationAbs        = filepath.Abs
	operationStat       = os.Stat
	operationMkdirAll   = os.MkdirAll
	operationChmod      = os.Chmod
	restoreOpenInput    = os.Open
	restoreOpenOutput   = os.OpenFile
	restoreCopy         = io.Copy
	restoreClose        = func(file *os.File) error { return file.Close() }
	restoreRemove       = os.Remove
	restoreOpenDatabase = Open
)
