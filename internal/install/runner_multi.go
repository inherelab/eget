package install

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gookit/goutil/x/ccolor"
	"github.com/inherelab/eget/internal/install/detect"
)

// MultiRunner is the batch entry point behind `download --all-assets`. It is an
// optional interface so existing Runner fakes stay valid.
type MultiRunner interface {
	RunAll(target string, opts Options) ([]RunResult, error)
}

type batchFailure struct {
	url string
	err error
}

// RunAll downloads every asset left by the filter chain and the target platform
// into one directory. Each asset goes through the ordinary single-asset flow
// into a staging directory first; its outputs are moved into the final location
// only when they do not collide with outputs another asset of this batch already
// produced. A failing asset is recorded and the batch continues.
func (r *InstallRunner) RunAll(target string, opts Options) ([]RunResult, error) {
	if r.Service == nil {
		return nil, fmt.Errorf("install service is required")
	}
	if err := opts.contextErr(); err != nil {
		return nil, err
	}
	if opts.SelectFirst {
		return nil, fmt.Errorf("--all-assets cannot be combined with --select-first")
	}
	if opts.FallbackVersions > 0 {
		return nil, fmt.Errorf("--all-assets cannot be combined with --fallback-versions")
	}

	outDir, err := batchOutputDir(opts)
	if err != nil {
		return nil, err
	}

	output := r.Stdout
	if output == nil {
		output = io.Discard
	}
	if opts.Quiet {
		output = io.Discard
	}
	stderr := r.Stderr
	if stderr == nil {
		stderr = io.Discard
	}

	finder, tool, assets, err := r.openTarget(target, &opts, output)
	if err != nil {
		return nil, err
	}
	detector, err := r.Service.SelectDetector(&opts)
	if err != nil {
		return nil, err
	}
	multi, ok := detector.(detect.MultiDetector)
	if !ok {
		return nil, fmt.Errorf("this target does not support --all-assets")
	}
	urls, err := multi.DetectAll(assets)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	stagingRoot, err := os.MkdirTemp(outDir, ".eget-all-assets-")
	if err != nil {
		return nil, err
	}
	// Best-effort cleanup of everything staged by this batch.
	defer os.RemoveAll(stagingRoot)

	results := make([]RunResult, 0, len(urls))
	failures := make([]batchFailure, 0)
	owned := make(map[string]string, len(urls))

	for i, url := range urls {
		stagingDir := filepath.Join(stagingRoot, fmt.Sprint(i))
		if err := os.MkdirAll(stagingDir, 0o755); err != nil {
			failures = append(failures, batchFailure{url: url, err: err})
			continue
		}
		// opts is copied per asset: verification fields filled for one asset's
		// digest must never leak into the next asset. Output lines are rewritten
		// so they show the final paths instead of the staging directory.
		assetOpts := opts
		assetOpts.Output = stagingDir
		assetOutput := stagingPathWriter{w: output, from: stagingDir, to: outDir}
		res, runErr := r.runAssetURL(finder, tool, url, assets, assetOpts, assetOutput)
		if runErr != nil {
			failures = append(failures, batchFailure{url: url, err: runErr})
			os.RemoveAll(stagingDir)
			continue
		}
		moved, moveErr := commitAssetOutputs(url, stagingDir, outDir, res.ExtractedFiles, owned)
		os.RemoveAll(stagingDir)
		if moveErr != nil {
			failures = append(failures, batchFailure{url: url, err: moveErr})
			continue
		}
		res.ExtractedFiles = moved
		results = append(results, res)
	}

	// Rename rules apply to each asset; report rules that matched nothing once
	// over the whole batch instead of warning about other tools' rules per asset.
	warnUnmatchedRenamePatterns(stderr, opts.RenameFiles, batchExtractedFiles(results))

	if len(failures) > 0 {
		ccolor.Fprintf(stderr, "❌ %d of %d assets failed:\n", len(failures), len(urls))
		for _, failure := range failures {
			ccolor.Fprintf(stderr, " - %s: %v\n", failure.url, failure.err)
		}
		return results, fmt.Errorf("%d of %d assets failed", len(failures), len(urls))
	}
	return results, nil
}

// stagingPathWriter rewrites the per-asset staging directory prefix to the
// batch output directory in the ordinary single-asset output, so progress and
// "Extracted ... to" lines name the path the file actually ends up at.
type stagingPathWriter struct {
	w        io.Writer
	from, to string
}

func (s stagingPathWriter) Write(p []byte) (int, error) {
	if s.from == "" || s.w == nil {
		return len(p), nil
	}
	if _, err := io.WriteString(s.w, strings.ReplaceAll(string(p), s.from, s.to)); err != nil {
		return 0, err
	}
	return len(p), nil
}

// commitAssetOutputs moves one asset's staged outputs into outDir after checking
// none of their final paths was already produced by an earlier asset of this
// batch. A collision fails this asset without touching the earlier outputs.
func commitAssetOutputs(url, stagingDir, outDir string, staged []string, owned map[string]string) ([]string, error) {
	type pendingMove struct{ src, dst string }
	plan := make([]pendingMove, 0, len(staged))
	pendingKeys := make(map[string]bool, len(staged))
	for _, src := range staged {
		if src == "" || src == "-" {
			continue
		}
		rel, err := filepath.Rel(stagingDir, src)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return nil, fmt.Errorf("staged output outside the staging directory: %s", src)
		}
		dst := filepath.Join(outDir, rel)
		key := batchPathKey(dst)
		if owner, exists := owned[key]; exists {
			return nil, fmt.Errorf("output conflict: %s already produced by %s", dst, owner)
		}
		if pendingKeys[key] {
			return nil, fmt.Errorf("output conflict: %s produced twice by the same asset", dst)
		}
		pendingKeys[key] = true
		plan = append(plan, pendingMove{src: src, dst: dst})
	}

	moved := make([]string, 0, len(plan))
	for _, item := range plan {
		if err := os.MkdirAll(filepath.Dir(item.dst), 0o755); err != nil {
			return moved, err
		}
		if err := moveFile(item.src, item.dst); err != nil {
			return moved, err
		}
		moved = append(moved, item.dst)
	}
	for _, dst := range moved {
		owned[batchPathKey(dst)] = url
	}
	return moved, nil
}

// batchPathKey normalises an output path for intra-batch collision checks;
// Windows paths compare case-insensitively.
func batchPathKey(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}

// batchOutputDir validates the --to target for `--all-assets`: it must be a
// directory. An empty target means the current directory; a non-existing path
// without a file extension is treated as a directory to create; an existing
// regular file, a path that looks like a file name, or "-" are rejected.
func batchOutputDir(opts Options) (string, error) {
	out := strings.TrimSpace(opts.Output)
	if out == "-" {
		return "", fmt.Errorf("--all-assets requires a directory target, not -")
	}
	if out == "" {
		return ".", nil
	}
	if info, err := os.Stat(out); err == nil {
		if info.IsDir() {
			return filepath.Clean(out), nil
		}
		return "", fmt.Errorf("--all-assets requires a directory target: %s is a file", out)
	}
	if strings.HasSuffix(out, "/") || strings.HasSuffix(out, "\\") {
		return filepath.Clean(out), nil
	}
	if filepath.Ext(filepath.Base(out)) != "" {
		return "", fmt.Errorf("--all-assets requires a directory target: %s looks like a file name", out)
	}
	return filepath.Clean(out), nil
}

func batchExtractedFiles(results []RunResult) []string {
	files := make([]string, 0)
	for _, res := range results {
		files = append(files, res.ExtractedFiles...)
	}
	return files
}
