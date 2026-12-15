package install

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/inherelab/eget/internal/filekind"
)

func writeReaderWithModTime(r io.Reader, rename string, mode fs.FileMode, modTime time.Time) error {
	if rename[0] == '-' {
		_, err := io.Copy(os.Stdout, r)
		return err
	}
	os.Remove(rename)
	if err := os.MkdirAll(filepath.Dir(rename), 0o755); err != nil {
		return err
	}
	f, err := openReplaceFile(rename, mode)
	if err != nil {
		return err
	}
	if _, err = io.Copy(f, r); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return applyModTime(rename, modTime)
}

// minArchiveModTime is the earliest timestamp FAT/exFAT volumes can store (zip
// archives share the same floor). Many tarballs record the Unix epoch for every
// entry; writing that time back fails on such volumes with Windows
// ERROR_INVALID_PARAMETER and used to abort the rest of the extraction.
var minArchiveModTime = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

func applyModTime(path string, modTime time.Time) error {
	if modTime.IsZero() || modTime.Before(minArchiveModTime) {
		return nil
	}
	return os.Chtimes(path, modTime, modTime)
}

func modeFrom(fname string, mode fs.FileMode) fs.FileMode {
	if isExec(fname, mode) {
		// 0o200: archives such as protoc's ship executables as r-xr-xr-x, and a
		// read-only target cannot be truncated by the next update (issue #69).
		return mode | 0o111 | 0o200
	}
	return mode
}

func rename(file string, nameguess string) string {
	if isDefinitelyNotExec(file) {
		return file
	}
	switch filekind.ExecutableSuffixExact(file) {
	case filekind.ExtAppImage:
		return file[:len(file)-len(filekind.ExtAppImage)]
	case filekind.ExtExe:
		return file
	default:
		return nameguess
	}
}

// notExecBaseNames are base names that never denote an executable.
var notExecBaseNames = map[string]bool{
	"license": true, "copying": true, "notice": true, "readme": true,
	"changelog": true, "changes": true, "authors": true, "contributors": true,
}

func isDefinitelyNotExec(file string) bool {
	if notExecBaseNames[strings.ToLower(filepath.Base(file))] {
		return true
	}
	return filekind.IsNonExecutableExact(file)
}

func isExec(file string, mode os.FileMode) bool {
	if isDefinitelyNotExec(file) {
		return false
	}
	return filekind.IsExecutableExact(file) || !strings.Contains(file, ".") || mode&0o111 != 0
}
