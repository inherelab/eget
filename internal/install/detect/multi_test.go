package detect

import (
	"regexp"
	"testing"

	"github.com/gookit/goutil/x/assert"
)

func TestDetectAllKeepsEveryPlatformMatchAfterAssetFilters(t *testing.T) {
	system, err := NewSystemDetector("windows", "amd64")
	assert.NoErr(t, err)
	chain := NewChain([]Detector{
		NewAssetDetector("^(clang-format|clang-tidy)-", false, regexp.MustCompile("^(clang-format|clang-tidy)-")),
	}, system)

	got, err := chain.(MultiDetector).DetectAll([]string{
		"https://example.com/clang-format-23_windows-amd64.exe",
		"https://example.com/clang-tidy-23_windows-amd64.exe",
		"https://example.com/clang-format-23_windows-arm64.exe",
		"https://example.com/clang-format-23_linux-amd64",
		"https://example.com/clang-format-23_windows-amd64.exe.sha256",
		"https://example.com/other-23_windows-amd64.exe",
		"https://example.com/latest.yml",
	})

	assert.NoErr(t, err)
	assert.Eq(t, []string{
		"https://example.com/clang-format-23_windows-amd64.exe",
		"https://example.com/clang-tidy-23_windows-amd64.exe",
	}, got)
}

func TestDetectAllDoesNotFallBackToOtherPlatforms(t *testing.T) {
	tests := []struct {
		name   string
		assets []string
	}{
		{
			name: "only other platform assets",
			assets: []string{
				"https://example.com/tool-linux-amd64.tar.gz",
				"https://example.com/tool-darwin-arm64.tar.gz",
			},
		},
		{
			// Detect would pick the os-only entry; batch mode must not.
			name:   "os match without an arch token",
			assets: []string{"https://example.com/tool-windows.exe"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			system, err := NewSystemDetector("windows", "amd64")
			assert.NoErr(t, err)

			got, err := system.(MultiDetector).DetectAll(tt.assets)
			assert.Err(t, err)
			assert.Contains(t, err.Error(), "no assets match windows/amd64")
			assert.True(t, len(got) == 0)
		})
	}
}

func TestDetectAllKeepsEveryArchMatchWithoutLibcConvergence(t *testing.T) {
	system, err := NewSystemDetector("linux", "amd64")
	assert.NoErr(t, err)

	got, err := system.(MultiDetector).DetectAll([]string{
		"https://example.com/tool_1.0_linux_amd64_gnu.tar.gz",
		"https://example.com/tool_1.0_linux_amd64_musl.tar.gz",
		"https://example.com/tool_1.0_linux_arm64.tar.gz",
	})

	assert.NoErr(t, err)
	assert.Eq(t, []string{
		"https://example.com/tool_1.0_linux_amd64_gnu.tar.gz",
		"https://example.com/tool_1.0_linux_amd64_musl.tar.gz",
	}, got)
}

func TestDetectAllAllSystemReturnsInstallableAssets(t *testing.T) {
	got, err := NewAllDetector().(MultiDetector).DetectAll([]string{
		"https://example.com/tool-a.exe",
		"https://example.com/tool-b.zip",
		"https://example.com/tool-a.exe.sha256",
		"https://example.com/latest.yml",
	})

	assert.NoErr(t, err)
	assert.Eq(t, []string{
		"https://example.com/tool-a.exe",
		"https://example.com/tool-b.zip",
	}, got)
}

func TestDetectAllAssetFilterMissAndExclusion(t *testing.T) {
	t.Run("filter miss", func(t *testing.T) {
		d := NewAssetDetector("oxfmt", false, nil)
		got, err := d.(MultiDetector).DetectAll([]string{"https://example.com/oxlint-x.zip"})
		assert.Err(t, err)
		assert.Contains(t, err.Error(), "asset `oxfmt` not found")
		assert.True(t, len(got) == 0)
	})

	t.Run("exclusion keeps the rest", func(t *testing.T) {
		system, err := NewSystemDetector("windows", "amd64")
		assert.NoErr(t, err)
		chain := NewChain([]Detector{NewAssetDetector("tidy", true, nil)}, system)

		got, err := chain.(MultiDetector).DetectAll([]string{
			"https://example.com/clang-format-23_windows-amd64.exe",
			"https://example.com/clang-tidy-23_windows-amd64.exe",
		})
		assert.NoErr(t, err)
		assert.Eq(t, []string{"https://example.com/clang-format-23_windows-amd64.exe"}, got)
	})

	t.Run("single filter narrows but keeps every match", func(t *testing.T) {
		system, err := NewSystemDetector("windows", "amd64")
		assert.NoErr(t, err)
		chain := NewChain([]Detector{NewAssetDetector("clang", false, nil)}, system)

		got, err := chain.(MultiDetector).DetectAll([]string{
			"https://example.com/clang-format-23_windows-amd64.exe",
			"https://example.com/clang-tidy-23_windows-amd64.exe",
			"https://example.com/llvm-symbolizer-23_windows-amd64.exe",
		})
		assert.NoErr(t, err)
		assert.Eq(t, []string{
			"https://example.com/clang-format-23_windows-amd64.exe",
			"https://example.com/clang-tidy-23_windows-amd64.exe",
		}, got)
	})
}
