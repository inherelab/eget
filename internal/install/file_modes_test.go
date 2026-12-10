package install

import (
	"io/fs"
	"testing"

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
