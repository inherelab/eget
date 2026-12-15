package install

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gookit/goutil/x/assert"
	sourcegithub "github.com/inherelab/eget/internal/source/github"
)

type multiTestAsset struct {
	url    string
	body   string
	digest bool
}

type multiRunnerHarness struct {
	runner    *InstallRunner
	stdout    *bytes.Buffer
	stderr    *bytes.Buffer
	downloads []string
}

// newMultiRunnerHarness fakes the GitHub release API and the asset downloads.
// failURLs make the matching download fail; every other URL serves its body.
func newMultiRunnerHarness(t *testing.T, assets []multiTestAsset, failURLs map[string]bool) *multiRunnerHarness {
	t.Helper()
	releaseJSON := multiTestReleaseJSON(assets)
	svc := NewDefaultService(nil, nil)
	svc.GitHubGetterFactory = func(opts Options) sourcegithub.HTTPGetter {
		return HTTPGetterFunc(func(url string) (*http.Response, error) {
			if !strings.HasSuffix(url, "/releases/latest") {
				t.Fatalf("unexpected GitHub API request %q", url)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Body:       io.NopCloser(strings.NewReader(releaseJSON)),
			}, nil
		})
	}

	bodies := make(map[string]string, len(assets))
	for _, asset := range assets {
		bodies[asset.url] = asset.body
	}
	h := &multiRunnerHarness{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	origGet := downloadGetWithOptions
	t.Cleanup(func() { downloadGetWithOptions = origGet })
	downloadGetWithOptions = func(url string, opts Options) (*http.Response, error) {
		h.downloads = append(h.downloads, url)
		if failURLs[url] {
			return nil, fmt.Errorf("connection reset while downloading %s", url)
		}
		body, ok := bodies[url]
		if !ok {
			t.Fatalf("unexpected download request %q", url)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	}

	h.runner = NewRunner(svc)
	h.runner.Stdout = h.stdout
	h.runner.Stderr = h.stderr
	return h
}

func multiTestReleaseJSON(assets []multiTestAsset) string {
	items := make([]string, 0, len(assets))
	for _, asset := range assets {
		digest := ""
		if asset.digest {
			sum := sha256.Sum256([]byte(asset.body))
			digest = fmt.Sprintf(`,"digest":"sha256:%s"`, hex.EncodeToString(sum[:]))
		}
		items = append(items, fmt.Sprintf(`{"browser_download_url":%q%s}`, asset.url, digest))
	}
	return fmt.Sprintf(`{"tag_name":"v1","assets":[%s]}`, strings.Join(items, ","))
}

func multiReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func assertNoStagingDirs(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".eget-all-assets-") {
			t.Fatalf("staging directory left behind: %s", entry.Name())
		}
	}
}

func TestRunAllDownloadsEveryMatchingAssetIntoOutputDir(t *testing.T) {
	const (
		formatURL = "https://github.com/owner/tools/releases/download/v1/clang-format-23_windows-amd64.exe"
		tidyURL   = "https://github.com/owner/tools/releases/download/v1/clang-tidy-23_windows-amd64.exe"
		linuxURL  = "https://github.com/owner/tools/releases/download/v1/clang-format-23_linux-amd64"
		metaURL   = "https://github.com/owner/tools/releases/download/v1/latest.yml"
	)
	h := newMultiRunnerHarness(t, []multiTestAsset{
		{url: formatURL, body: "format-binary", digest: true},
		{url: tidyURL, body: "tidy-binary", digest: true},
		{url: linuxURL, body: "linux-binary", digest: true},
		{url: metaURL, body: "version: 1"},
	}, nil)

	outDir := t.TempDir()
	results, err := h.runner.RunAll("owner/tools", Options{
		System:       "windows/amd64",
		Asset:        []string{"REG:^(clang-format|clang-tidy)-"},
		AllAssets:    true,
		DownloadOnly: true,
		Output:       outDir,
		RenameFiles: map[string]string{
			"clang-format-*.exe": "clang-format.exe",
			"clang-tidy-*.exe":   "clang-tidy.exe",
		},
	})

	assert.NoErr(t, err)
	assert.Eq(t, 2, len(results))
	// Asset order follows the release payload; the linux and metadata assets are
	// filtered out before any download, and each asset verifies its own digest.
	assert.Eq(t, []string{formatURL, tidyURL}, h.downloads)
	assert.Eq(t, "format-binary", multiReadFile(t, filepath.Join(outDir, "clang-format.exe")))
	assert.Eq(t, "tidy-binary", multiReadFile(t, filepath.Join(outDir, "clang-tidy.exe")))
	assert.Eq(t, "", h.stderr.String())
	// The single-asset output lines name the final path, never the staging tree.
	assert.NotContains(t, h.stdout.String(), ".eget-all-assets-")
	assert.Contains(t, h.stdout.String(), filepath.Join(outDir, "clang-format.exe"))
	assertNoStagingDirs(t, outDir)
}

func TestRunAllFailsAssetWhoseOutputCollidesWithBatchOutput(t *testing.T) {
	const (
		firstURL  = "https://github.com/owner/tools/releases/download/v1/tool-a-23_windows-amd64.exe"
		secondURL = "https://github.com/owner/tools/releases/download/v1/tool-b-23_windows-amd64.exe"
	)
	h := newMultiRunnerHarness(t, []multiTestAsset{
		{url: firstURL, body: "first-binary"},
		{url: secondURL, body: "second-binary"},
	}, nil)

	outDir := t.TempDir()
	results, err := h.runner.RunAll("owner/tools", Options{
		System:       "windows/amd64",
		AllAssets:    true,
		DownloadOnly: true,
		Output:       outDir,
		RenameFiles: map[string]string{
			"tool-a-*.exe": "tool.exe",
			"tool-b-*.exe": "tool.exe",
		},
	})

	assert.Err(t, err)
	assert.Contains(t, err.Error(), "1 of 2 assets failed")
	assert.Eq(t, 1, len(results))
	// The conflicting second asset must not overwrite the first asset's output.
	assert.Eq(t, "first-binary", multiReadFile(t, filepath.Join(outDir, "tool.exe")))
	assert.Contains(t, h.stderr.String(), "output conflict")
	assert.Contains(t, h.stderr.String(), secondURL)
	assertNoStagingDirs(t, outDir)
}

func TestRunAllContinuesAfterDownloadFailure(t *testing.T) {
	const (
		firstURL  = "https://github.com/owner/tools/releases/download/v1/tool-a-23_windows-amd64.exe"
		secondURL = "https://github.com/owner/tools/releases/download/v1/tool-b-23_windows-amd64.exe"
	)
	h := newMultiRunnerHarness(t, []multiTestAsset{
		{url: firstURL, body: "first-binary"},
		{url: secondURL, body: "second-binary"},
	}, map[string]bool{firstURL: true})

	outDir := t.TempDir()
	results, err := h.runner.RunAll("owner/tools", Options{
		System:       "windows/amd64",
		AllAssets:    true,
		DownloadOnly: true,
		Output:       outDir,
	})

	assert.Err(t, err)
	assert.Contains(t, err.Error(), "1 of 2 assets failed")
	assert.Eq(t, 1, len(results))
	assert.Eq(t, "second-binary", multiReadFile(t, filepath.Join(outDir, "tool-b-23.exe")))
	assert.Contains(t, h.stderr.String(), firstURL)
	assert.Contains(t, h.stderr.String(), "1 of 2 assets failed")
	assertNoStagingDirs(t, outDir)
}

func TestRunAllAggregatesRenameWarningsOnce(t *testing.T) {
	const (
		firstURL  = "https://github.com/owner/tools/releases/download/v1/tool-a-23_windows-amd64.exe"
		secondURL = "https://github.com/owner/tools/releases/download/v1/tool-b-23_windows-amd64.exe"
	)
	h := newMultiRunnerHarness(t, []multiTestAsset{
		{url: firstURL, body: "first-binary"},
		{url: secondURL, body: "second-binary"},
	}, nil)

	outDir := t.TempDir()
	_, err := h.runner.RunAll("owner/tools", Options{
		System:       "windows/amd64",
		AllAssets:    true,
		DownloadOnly: true,
		Output:       outDir,
		RenameFiles: map[string]string{
			"tool-a-*.exe": "tool-a.exe",
			"nope-*.exe":   "nope.exe",
		},
	})

	assert.NoErr(t, err)
	// tool-a's rule matched one asset of the batch, so only the never-matching
	// rule is reported, and it is reported once for the whole batch.
	assert.Eq(t, 1, strings.Count(h.stderr.String(), "matched no extracted file"))
	assert.Contains(t, h.stderr.String(), "nope-*.exe")
	assert.NotContains(t, h.stderr.String(), "tool-a-*.exe")
}

func TestRunAllRejectsConflictingSelectionOptions(t *testing.T) {
	h := newMultiRunnerHarness(t, []multiTestAsset{
		{url: "https://github.com/owner/tools/releases/download/v1/tool-a-23_windows-amd64.exe", body: "binary"},
	}, nil)

	_, err := h.runner.RunAll("owner/tools", Options{
		System:       "windows/amd64",
		AllAssets:    true,
		SelectFirst:  true,
		DownloadOnly: true,
	})
	assert.Err(t, err)
	assert.Contains(t, err.Error(), "--all-assets cannot be combined with --select-first")

	_, err = h.runner.RunAll("owner/tools", Options{
		System:           "windows/amd64",
		AllAssets:        true,
		FallbackVersions: 2,
		DownloadOnly:     true,
	})
	assert.Err(t, err)
	assert.Contains(t, err.Error(), "--all-assets cannot be combined with --fallback-versions")

	assert.Eq(t, 0, len(h.downloads))
}

func TestBatchOutputDirRules(t *testing.T) {
	dir := t.TempDir()
	existingFile := filepath.Join(dir, "tool.exe")
	assert.NoErr(t, os.WriteFile(existingFile, []byte("bin"), 0o644))
	newDir := filepath.Join(dir, "llvm-tools")

	tests := []struct {
		name    string
		output  string
		want    string
		wantErr bool
	}{
		{name: "empty uses current dir", output: "", want: "."},
		{name: "existing directory", output: dir, want: filepath.Clean(dir)},
		{name: "new path without extension", output: newDir, want: filepath.Clean(newDir)},
		{name: "trailing separator", output: newDir + string(os.PathSeparator), want: filepath.Clean(newDir)},
		{name: "existing file", output: existingFile, wantErr: true},
		{name: "new path with extension", output: filepath.Join(dir, "archive.tar.gz"), wantErr: true},
		{name: "stdout", output: "-", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := batchOutputDir(Options{Output: tt.output})
			assert.Eq(t, tt.wantErr, err != nil)
			if !tt.wantErr {
				assert.Eq(t, tt.want, got)
			}
		})
	}
}
