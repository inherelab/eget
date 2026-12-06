package install

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/gookit/goutil/x/assert"
	sourcesf "github.com/inherelab/eget/internal/source/sourceforge"
)

func TestResolveCandidateSelectsUniqueNameMatch(t *testing.T) {
	runner := &InstallRunner{Stderr: io.Discard}
	runner.Prompt = func(title, filterPrompt string, choices []string, _ int) (int, error) {
		t.Fatalf("expected --name to avoid prompt, got choices %#v", choices)
		return 0, nil
	}

	got, err := runner.resolveCandidate("gookit/greq", []string{
		"https://github.com/gookit/greq/releases/download/v0.6.0/gbench-v0.6.0-windows-amd64.zip",
		"https://github.com/gookit/greq/releases/download/v0.6.0/greq-v0.6.0-windows-amd64.zip",
	}, Options{Name: "gbench"}, "")

	assert.NoErr(t, err)
	assert.Eq(t, "https://github.com/gookit/greq/releases/download/v0.6.0/gbench-v0.6.0-windows-amd64.zip", got)
}

func TestResolveCandidateKeepsPromptWhenNameMatchIsAmbiguous(t *testing.T) {
	runner := &InstallRunner{Stderr: io.Discard}
	prompted := false
	runner.Prompt = func(title, filterPrompt string, choices []string, _ int) (int, error) {
		prompted = true
		assert.Eq(t, "Select package resource v0.6.0", title)
		assert.Eq(t, "Filter assets", filterPrompt)
		assert.Eq(t, []string{
			"gbench-v0.6.0-windows-amd64.zip",
			"gbench-lite-v0.6.0-windows-amd64.zip",
		}, choices)
		return 1, nil
	}

	got, err := runner.resolveCandidate("gookit/greq", []string{
		"https://github.com/gookit/greq/releases/download/v0.6.0/gbench-v0.6.0-windows-amd64.zip",
		"https://github.com/gookit/greq/releases/download/v0.6.0/gbench-lite-v0.6.0-windows-amd64.zip",
	}, Options{Name: "gbench"}, "v0.6.0")

	assert.NoErr(t, err)
	assert.True(t, prompted)
	assert.Eq(t, "https://github.com/gookit/greq/releases/download/v0.6.0/gbench-lite-v0.6.0-windows-amd64.zip", got)
}

func TestResolveCandidateDecodesPromptChoices(t *testing.T) {
	runner := &InstallRunner{Stderr: io.Discard}
	runner.Prompt = func(title, filterPrompt string, choices []string, _ int) (int, error) {
		assert.Eq(t, []string{
			"WinDjView Extended 4.1.zip",
			"bad%ZZ.zip",
		}, choices)
		return 0, nil
	}
	candidates := []string{
		"https://example.com/WinDjView%20Extended%204.1.zip",
		"https://example.com/bad%ZZ.zip",
	}

	got, err := runner.resolveCandidate("windjviewextended", candidates, Options{}, "4.1")

	assert.NoErr(t, err)
	assert.Eq(t, candidates[0], got)
}

func TestResolveCandidateSelectFirstWithoutPrompt(t *testing.T) {
	runner := &InstallRunner{Stderr: io.Discard}
	runner.Prompt = func(title, filterPrompt string, choices []string, _ int) (int, error) {
		t.Fatalf("expected --select-first to avoid prompt, got choices %#v", choices)
		return 0, nil
	}
	candidates := []string{
		"https://example.com/WinDjView%20Extended%204.1.zip",
		"https://example.com/WinDjView%20Extended%204.0.1.zip",
	}

	got, err := runner.resolveCandidate("windjviewextended", candidates, Options{SelectFirst: true}, "4.1")

	assert.NoErr(t, err)
	assert.Eq(t, candidates[0], got)
}

func TestResolveCandidateQuietStillPrompts(t *testing.T) {
	prompted := false
	runner := &InstallRunner{Stderr: io.Discard}
	runner.Prompt = func(title, filterPrompt string, choices []string, _ int) (int, error) {
		prompted = true
		return 1, nil
	}
	candidates := []string{
		"https://example.com/tool-windows-amd64.zip",
		"https://example.com/tool-linux-amd64.zip",
	}

	got, err := runner.resolveCandidate("tool", candidates, Options{Quiet: true}, "1.0")

	assert.NoErr(t, err)
	assert.True(t, prompted)
	assert.Eq(t, candidates[1], got)
}

func TestResolveCandidateAutoSelectsWindowsMSVCVariant(t *testing.T) {
	runner := &InstallRunner{Stderr: io.Discard}
	runner.Prompt = func(title, filterPrompt string, choices []string, _ int) (int, error) {
		t.Fatalf("expected Windows MSVC variant to avoid prompt, got choices %#v", choices)
		return 0, nil
	}

	got, err := runner.resolveCandidate("sharkdp/fd", []string{
		"https://github.com/sharkdp/fd/releases/download/v10.4.2/fd-v10.4.2-x86_64-pc-windows-gnu.zip",
		"https://github.com/sharkdp/fd/releases/download/v10.4.2/fd-v10.4.2-x86_64-pc-windows-msvc.zip",
	}, Options{System: "windows/amd64"}, "v10.4.2")

	assert.NoErr(t, err)
	assert.Eq(t, "https://github.com/sharkdp/fd/releases/download/v10.4.2/fd-v10.4.2-x86_64-pc-windows-msvc.zip", got)
}

func TestResolveCandidateAutoSelectsPreviousAssetPattern(t *testing.T) {
	runner := &InstallRunner{Stderr: io.Discard}
	runner.InstalledLoad = func() (map[string]string, map[string]string, error) {
		return map[string]string{"upx": "upx-5.1.0-win64.zip"}, nil, nil
	}
	runner.Prompt = func(title, filterPrompt string, choices []string, _ int) (int, error) {
		t.Fatalf("expected previous asset pattern to avoid prompt, got choices %#v", choices)
		return 0, nil
	}

	got, err := runner.resolveCandidate("upx", []string{
		"https://github.com/upx/upx/releases/download/v5.2.0/upx-5.2.0-win32.zip",
		"https://github.com/upx/upx/releases/download/v5.2.0/upx-5.2.0-win64.zip",
	}, Options{System: "windows/amd64"}, "v5.2.0")

	assert.NoErr(t, err)
	assert.Eq(t, "https://github.com/upx/upx/releases/download/v5.2.0/upx-5.2.0-win64.zip", got)
}

func TestResolveCandidateAutoSelectsPreviousInstallerVariant(t *testing.T) {
	runner := &InstallRunner{Stderr: io.Discard}
	runner.InstalledLoad = func() (map[string]string, map[string]string, error) {
		return map[string]string{"t8y2/dbx": "DBX_0.5.42_x64-setup.exe"}, nil, nil
	}
	runner.Prompt = func(title, filterPrompt string, choices []string, _ int) (int, error) {
		t.Fatalf("expected previous installer pattern to avoid prompt, got choices %#v", choices)
		return 0, nil
	}

	got, err := runner.resolveCandidate("t8y2/dbx", []string{
		"https://github.com/t8y2/dbx/releases/download/v0.5.45/DBX_0.5.45_x64-setup.exe",
		"https://github.com/t8y2/dbx/releases/download/v0.5.45/DBX_0.5.45_x64-webview2-offline-setup.exe",
		"https://github.com/t8y2/dbx/releases/download/v0.5.45/DBX_0.5.45_x64_en-US.msi",
	}, Options{System: "windows/amd64"}, "v0.5.45")

	assert.NoErr(t, err)
	assert.Eq(t, "https://github.com/t8y2/dbx/releases/download/v0.5.45/DBX_0.5.45_x64-setup.exe", got)
}

func TestResolveCandidateKeepsPromptWhenPreviousVariantDiffersByNumberedFeature(t *testing.T) {
	runner := &InstallRunner{Stderr: io.Discard}
	runner.InstalledLoad = func() (map[string]string, map[string]string, error) {
		return map[string]string{"owner/tool": "tool-1.0.0-cuda_11-linux-x86_64.tar.gz"}, nil, nil
	}
	prompted := false
	runner.Prompt = func(title, filterPrompt string, choices []string, _ int) (int, error) {
		prompted = true
		return 0, nil
	}

	_, err := runner.resolveCandidate("owner/tool", []string{
		"https://example.com/tool-1.1.0-cuda_12-linux-x86_64.tar.gz",
		"https://example.com/tool-1.1.0-cpu-linux-x86_64.tar.gz",
	}, Options{System: "linux/amd64"}, "v1.1.0")

	assert.NoErr(t, err)
	assert.True(t, prompted)
}

func TestResolveCandidateErrorListsCandidatesWithoutPrompt(t *testing.T) {
	runner := &InstallRunner{Stderr: io.Discard}

	_, err := runner.resolveCandidate("trycua/cua", []string{
		"https://github.com/trycua/cua/releases/download/cua-driver-rs-v0.34.0/cua-driver-rs-0.34.0-windows-x86_64.zip",
		"https://github.com/trycua/cua/releases/download/cua-driver-rs-v0.34.0/cua-driver-rs-0.34.0-windows-x86_64-binary.zip",
	}, Options{System: "windows/amd64"}, "cua-driver-rs-v0.34.0")

	assert.True(t, err != nil)
	assert.Contains(t, err.Error(), "2 candidates found")
	assert.Contains(t, err.Error(), "cua-driver-rs-0.34.0-windows-x86_64-binary.zip")
}

func TestResolveCandidateKeepsPromptForNonToolchainWindowsVariants(t *testing.T) {
	runner := &InstallRunner{Stderr: io.Discard}
	prompted := false
	runner.Prompt = func(title, filterPrompt string, choices []string, _ int) (int, error) {
		prompted = true
		assert.Eq(t, []string{
			"tool-v1.0.0-x86_64-pc-windows-msvc.zip",
			"tool-v1.0.0-x86_64-pc-windows-portable.zip",
		}, choices)
		return 1, nil
	}

	got, err := runner.resolveCandidate("owner/tool", []string{
		"https://github.com/owner/tool/releases/download/v1.0.0/tool-v1.0.0-x86_64-pc-windows-msvc.zip",
		"https://github.com/owner/tool/releases/download/v1.0.0/tool-v1.0.0-x86_64-pc-windows-portable.zip",
	}, Options{System: "windows/amd64"}, "v1.0.0")

	assert.NoErr(t, err)
	assert.True(t, prompted)
	assert.Eq(t, "https://github.com/owner/tool/releases/download/v1.0.0/tool-v1.0.0-x86_64-pc-windows-portable.zip", got)
}

func TestResolveCandidateKeepsPromptForWindowsToolchainArchMismatch(t *testing.T) {
	runner := &InstallRunner{Stderr: io.Discard}
	prompted := false
	runner.Prompt = func(title, filterPrompt string, choices []string, _ int) (int, error) {
		prompted = true
		return 0, nil
	}

	got, err := runner.resolveCandidate("sharkdp/fd", []string{
		"https://github.com/sharkdp/fd/releases/download/v10.4.2/fd-v10.4.2-x86_64-pc-windows-gnu.zip",
		"https://github.com/sharkdp/fd/releases/download/v10.4.2/fd-v10.4.2-x86_64-pc-windows-msvc.zip",
	}, Options{System: "windows/arm64"}, "v10.4.2")

	assert.NoErr(t, err)
	assert.True(t, prompted)
	assert.Eq(t, "https://github.com/sharkdp/fd/releases/download/v10.4.2/fd-v10.4.2-x86_64-pc-windows-gnu.zip", got)
}

func TestResolveExtractedFileUsesExtractedFilePromptTitle(t *testing.T) {
	runner := &InstallRunner{Stderr: io.Discard}
	prompted := false
	runner.Prompt = func(title, filterPrompt string, choices []string, _ int) (int, error) {
		prompted = true
		assert.Eq(t, "Select extracted file", title)
		assert.Eq(t, "Filter files", filterPrompt)
		assert.Eq(t, []string{"gsa.exe", "gsa-helper.exe", "all"}, choices)
		return 0, nil
	}

	selected, all, err := runner.resolveExtractedFile([]ExtractedFile{
		{ArchiveName: `gsa.exe`, Name: `gsa.exe`, mode: 0o666},
		{ArchiveName: `gsa-helper.exe`, Name: `gsa-helper.exe`, mode: 0o666},
	}, Options{System: "windows/amd64"})

	assert.NoErr(t, err)
	assert.True(t, prompted)
	assert.False(t, all)
	assert.Eq(t, `gsa.exe`, selected.ArchiveName)
}

func TestRunFallsBackToOlderSourceForgeVersionWhenAssetMissing(t *testing.T) {
	responses := map[string]string{
		"https://sourceforge.net/projects/keepass/files/Translations%202.x/": `
<script>
net.sf.files = {
  "2.59": {"name":"2.59","full_path":"/Translations 2.x/2.59","type":"d"},
  "2.60": {"name":"2.60","full_path":"/Translations 2.x/2.60","type":"d"},
  "2.61": {"name":"2.61","full_path":"/Translations 2.x/2.61","type":"d"}
};
</script>`,
		"https://sourceforge.net/projects/keepass/files/Translations%202.x/2.61/": `
<script>
net.sf.files = {
  "Spanish.zip": {
    "name":"Spanish.zip",
    "download_url":"https://downloads.sourceforge.net/project/keepass/Translations%202.x/2.61/Spanish.zip",
    "full_path":"/Translations 2.x/2.61/Spanish.zip",
    "type":"f"
  }
};
</script>`,
		"https://sourceforge.net/projects/keepass/files/Translations%202.x/2.60/": `
<script>
net.sf.files = {
  "German.zip": {
    "name":"German.zip",
    "download_url":"https://downloads.sourceforge.net/project/keepass/Translations%202.x/2.60/German.zip",
    "full_path":"/Translations 2.x/2.60/German.zip",
    "type":"f"
  }
};
</script>`,
		"https://sourceforge.net/projects/keepass/files/Translations%202.x/2.59/": `
<script>
net.sf.files = {
  "Ukrainian.zip": {
    "name":"Ukrainian.zip",
    "download_url":"https://downloads.sourceforge.net/project/keepass/Translations%202.x/2.59/Ukrainian.zip",
    "full_path":"/Translations 2.x/2.59/Ukrainian.zip",
    "type":"f"
  }
};
</script>`,
	}
	var sourceForgeRequests []string
	svc := NewDefaultService(nil, nil)
	svc.SourceForgeGetterFactory = func(opts Options) sourcesf.HTTPGetter {
		return HTTPGetterFunc(func(url string) (*http.Response, error) {
			sourceForgeRequests = append(sourceForgeRequests, url)
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(responses[url])),
			}, nil
		})
	}

	var downloadedURL string
	origGetWithOptions := downloadGetWithOptions
	defer func() { downloadGetWithOptions = origGetWithOptions }()
	downloadGetWithOptions = func(url string, opts Options) (*http.Response, error) {
		downloadedURL = url
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("translation")),
		}, nil
	}

	outputDir := t.TempDir()
	runner := NewRunner(svc)
	runner.Stderr = io.Discard
	result, err := runner.Run("sourceforge:keepass/Translations 2.x", Options{
		FallbackVersions: 10,
		Asset:            []string{"Ukrainian", "zip"},
		DownloadOnly:     true,
		Output:           outputDir,
	})

	if err != nil {
		t.Fatalf("run sourceforge fallback: %v", err)
	}
	wantURL := "https://downloads.sourceforge.net/project/keepass/Translations%202.x/2.59/Ukrainian.zip"
	if result.URL != wantURL || downloadedURL != wantURL {
		t.Fatalf("expected fallback URL %q, got result=%q downloaded=%q", wantURL, result.URL, downloadedURL)
	}
	assertRequests := []string{
		"https://sourceforge.net/projects/keepass/files/Translations%202.x/",
		"https://sourceforge.net/projects/keepass/files/Translations%202.x/2.61/",
		"https://sourceforge.net/projects/keepass/files/Translations%202.x/",
		"https://sourceforge.net/projects/keepass/files/Translations%202.x/2.60/",
		"https://sourceforge.net/projects/keepass/files/Translations%202.x/2.59/",
	}
	if strings.Join(sourceForgeRequests, "\n") != strings.Join(assertRequests, "\n") {
		t.Fatalf("unexpected sourceforge requests:\n%v", strings.Join(sourceForgeRequests, "\n"))
	}
}

func TestDefaultCandidateIndexPrefersPreviousThenInstallable(t *testing.T) {
	choices := []string{
		"releases.win-arm64.json",
		"rustyfiles-1.1.1-win-arm64-delta.nupkg",
		"rustyfiles-win-arm64-Portable.zip",
		"rustyfiles-win-Portable.zip",
		"rustyfiles-win-Setup.exe",
	}

	// No history: the first architecture-neutral asset eget can install, not the manifest in
	// slot 0 and not the arm64 build in slot 2.
	assert.Eq(t, 3, defaultCandidateIndex(choices, "", "amd64"))
	// A previous selection that is still offered wins over the scan.
	assert.Eq(t, 4, defaultCandidateIndex(choices, "rustyfiles-win-Setup.exe", "amd64"))
	// An asset built for the target architecture beats an arch-neutral one.
	assert.Eq(t, 0, defaultCandidateIndex([]string{"tool-win-amd64.zip", "tool-win-Portable.zip"}, "", "amd64"))
	// Only a foreign-architecture build is installable: nothing better exists, still offer it.
	assert.Eq(t, 0, defaultCandidateIndex([]string{"tool-win-arm64.zip"}, "", "amd64"))
	// Nothing installable at all: fall back to the first entry, the old behaviour.
	assert.Eq(t, 0, defaultCandidateIndex([]string{"releases.win.json", "notes.txt"}, "", "amd64"))
}

func TestResolveCandidatePromptDefaultsPastManifestAssets(t *testing.T) {
	// gelenmedya/rustyfiles: manifests and the arm64 builds are listed before the
	// arch-neutral archives, so the prompt used to open on releases.win-arm64.json.
	runner := &InstallRunner{Stderr: io.Discard}
	gotDefault := -1
	var gotChoices []string
	runner.Prompt = func(title, filterPrompt string, choices []string, defaultIndex int) (int, error) {
		gotDefault = defaultIndex
		gotChoices = choices
		return defaultIndex, nil
	}

	const base = "https://github.com/gelenmedya/rustyfiles/releases/download/v1.1.1/"
	candidates := []string{
		base + "releases.win-arm64.json",
		base + "releases.win.json",
		base + "rustyfiles-1.1.1-win-arm64-delta.nupkg",
		base + "rustyfiles-1.1.1-win-arm64-full.nupkg",
		base + "rustyfiles-win-arm64-Portable.zip",
		base + "rustyfiles-win-arm64-Setup.exe",
		base + "rustyfiles-win-Portable.zip",
		base + "rustyfiles-win-Setup.exe",
	}

	got, err := runner.resolveCandidate("gelenmedya/rustyfiles", candidates, Options{}, "v1.1.1")

	assert.NoErr(t, err)
	assert.Eq(t, 6, gotDefault)
	assert.Eq(t, "rustyfiles-win-Portable.zip", gotChoices[gotDefault])
	assert.Eq(t, candidates[6], got)
}
