package app

import (
	"testing"

	"github.com/gookit/goutil/x/assert"
	"github.com/inherelab/eget/internal/install"
)

type fakeMultiRunner struct {
	fakeRunner
	allCalls  int
	allTarget string
	allOpts   install.Options
	results   []RunResult
	allErr    error
}

func (f *fakeMultiRunner) RunAll(target string, opts install.Options) ([]RunResult, error) {
	f.allCalls++
	f.allTarget = target
	f.allOpts = opts
	return f.results, f.allErr
}

func TestDownloadAllTargetRunsBatchDownloadWithoutRecordingInstalledState(t *testing.T) {
	runner := &fakeMultiRunner{results: []RunResult{
		{URL: "https://example.com/tool-a.exe"},
		{URL: "https://example.com/tool-b.exe"},
	}}
	store := &fakeInstalledStore{}
	svc := Service{Runner: runner, Store: store}

	results, err := svc.DownloadAllTarget("https://example.com/tools", install.Options{
		AllAssets: true,
		Output:    "./tools",
	})
	assert.NoErr(t, err)
	assert.Eq(t, 2, len(results))
	assert.Eq(t, 1, runner.allCalls)
	assert.Eq(t, "https://example.com/tools", runner.allTarget)
	assert.True(t, runner.allOpts.DownloadOnly)
	assert.Eq(t, "./tools", runner.allOpts.Output)
	assert.Eq(t, 0, runner.calls)
	assert.Eq(t, 0, store.calls)
}

func TestDownloadAllTargetRejectsRunnerWithoutBatchSupport(t *testing.T) {
	svc := Service{Runner: &fakeRunner{}}

	_, err := svc.DownloadAllTarget("https://example.com/tools", install.Options{AllAssets: true})

	assert.Err(t, err)
	assert.Contains(t, err.Error(), "does not support --all-assets")
}
