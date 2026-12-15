package install

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gookit/goutil/x/assert"
)

func TestModeFromKeepsOwnerWritableForExecutables(t *testing.T) {
	cases := []struct {
		name string
		file string
		mode fs.FileMode
		want fs.FileMode
	}{
		// protoc ships r-xr-xr-x; the next update needs the owner write bit.
		{name: "read-only executable", file: "protoc", mode: 0o555, want: 0o755},
		{name: "read-only exe", file: "protoc.exe", mode: 0o555, want: 0o755},
		{name: "already writable executable", file: "fd", mode: 0o755, want: 0o755},
		{name: "plain data file keeps its mode", file: "readme.txt", mode: 0o644, want: 0o644},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			assert.Eq(t, tt.want, modeFrom(tt.file, tt.mode))
		})
	}
}

func TestApplyModTimeSkipsTimesFATCannotStore(t *testing.T) {
	base := time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		modTime time.Time
	}{
		// Go's zero time is "no timestamp", the epoch is what tarballs such as
		// cpp-linter's clang-tools bundle record, and 1979 is below the FAT floor.
		{name: "go zero time", modTime: time.Time{}},
		{name: "unix epoch", modTime: time.Unix(0, 0)},
		{name: "before FAT floor", modTime: time.Date(1979, 12, 31, 23, 59, 59, 0, time.UTC)},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "clang-format.exe")
			assert.NoErr(t, os.WriteFile(path, []byte("bin"), 0o644))
			assert.NoErr(t, os.Chtimes(path, base, base))

			assert.NoErr(t, applyModTime(path, tt.modTime))

			info, err := os.Stat(path)
			assert.NoErr(t, err)
			assert.Eq(t, base, info.ModTime().UTC())
		})
	}
}

func TestApplyModTimeAppliesStorableTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clang-format.exe")
	assert.NoErr(t, os.WriteFile(path, []byte("bin"), 0o644))
	want := time.Date(2026, 4, 30, 11, 32, 59, 0, time.UTC)

	assert.NoErr(t, applyModTime(path, want))

	info, err := os.Stat(path)
	assert.NoErr(t, err)
	assert.Eq(t, want, info.ModTime().UTC())
}

func TestApplyModTimeReportsMissingFile(t *testing.T) {
	want := time.Date(2026, 4, 30, 11, 32, 59, 0, time.UTC)
	assert.Err(t, applyModTime(filepath.Join(t.TempDir(), "missing.exe"), want))
}
