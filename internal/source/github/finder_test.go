package github

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gookit/goutil/x/assert"
)

type fakeGetter struct {
	responses map[string]*http.Response
	errs      map[string]error
}

func (f *fakeGetter) Get(url string) (*http.Response, error) {
	if err := f.errs[url]; err != nil {
		return nil, err
	}
	if resp, ok := f.responses[url]; ok {
		return resp, nil
	}
	return nil, fmt.Errorf("unexpected url: %s", url)
}

func jsonResponse(statusCode int, body string) *http.Response {
	return &http.Response{
		StatusCode: statusCode,
		Status:     fmt.Sprintf("%d %s", statusCode, http.StatusText(statusCode)),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestAssetFinderFind(t *testing.T) {
	getter := &fakeGetter{
		responses: map[string]*http.Response{
			"https://api.github.com/repos/inhere/markview/releases/latest": jsonResponse(http.StatusOK, `{"tag_name":"v1.2.3","assets":[{"id":100,"size":12,"updated_at":"2026-04-22T10:00:00Z","digest":"sha256:abc","browser_download_url":"https://example.com/tool.tar.gz"}],"created_at":"2026-04-18T00:00:00Z"}`),
		},
	}
	finder := NewAssetFinder("inhere/markview", "latest", false, time.Time{})
	finder.Getter = getter

	assets, err := finder.Find()
	if err != nil {
		t.Fatalf("Find(): %v", err)
	}
	if len(assets) != 1 || assets[0] != "https://example.com/tool.tar.gz" {
		t.Fatalf("assets = %#v", assets)
	}
	if finder.ReleaseVersion() != "v1.2.3" {
		t.Fatalf("ReleaseVersion() = %q", finder.ReleaseVersion())
	}
	id, size, updatedAt, digest, ok := finder.AssetMetadata("https://example.com/tool.tar.gz")
	if !ok {
		t.Fatal("expected selected asset metadata")
	}
	if id != 100 || size != 12 || digest != "sha256:abc" {
		t.Fatalf("unexpected asset metadata id=%d size=%d digest=%q", id, size, digest)
	}
	if !updatedAt.Equal(time.Date(2026, 4, 22, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected asset updated_at: %s", updatedAt)
	}
}

func TestAssetFinderFindMatchFallback(t *testing.T) {
	getter := &fakeGetter{
		responses: map[string]*http.Response{
			"https://api.github.com/repos/inhere/markview/releases/tags/v1.2.3":         jsonResponse(http.StatusNotFound, `{"message":"not found"}`),
			"https://api.github.com/repos/inhere/markview/releases?per_page=100&page=1": jsonResponse(http.StatusOK, `[{"tag_name":"v1.2.3-rc1","created_at":"2026-04-18T00:00:00Z","assets":[{"browser_download_url":"https://example.com/match.tar.gz"}]}]`),
		},
	}
	finder := NewAssetFinder("inhere/markview", "tags/v1.2.3", false, time.Time{})
	finder.Getter = getter

	assets, err := finder.Find()
	if err != nil {
		t.Fatalf("Find() fallback: %v", err)
	}
	if len(assets) != 1 || assets[0] != "https://example.com/match.tar.gz" {
		t.Fatalf("assets = %#v", assets)
	}
}

func TestAssetFinderFindPrereleaseLatest(t *testing.T) {
	getter := &fakeGetter{
		responses: map[string]*http.Response{
			"https://api.github.com/repos/inhere/markview/releases":                 jsonResponse(http.StatusOK, `[{"tag_name":"v2.0.0-rc1"}]`),
			"https://api.github.com/repos/inhere/markview/releases/tags/v2.0.0-rc1": jsonResponse(http.StatusOK, `{"assets":[{"browser_download_url":"https://example.com/rc1.tar.gz"}],"created_at":"2026-04-18T00:00:00Z"}`),
		},
	}
	finder := NewAssetFinder("inhere/markview", "latest", true, time.Time{})
	finder.Getter = getter

	assets, err := finder.Find()
	if err != nil {
		t.Fatalf("Find() prerelease latest: %v", err)
	}
	if finder.Tag != "tags/v2.0.0-rc1" {
		t.Fatalf("Tag = %q", finder.Tag)
	}
	if len(assets) != 1 || assets[0] != "https://example.com/rc1.tar.gz" {
		t.Fatalf("assets = %#v", assets)
	}
}

// A repository that publishes prereleases only has no latest release: the API
// answers 404 and eget resolves the newest release instead of failing.
func TestAssetFinderFindFallsBackWhenNoStableLatest(t *testing.T) {
	getter := &fakeGetter{
		responses: map[string]*http.Response{
			"https://api.github.com/repos/colitu/linux/releases/latest":      jsonResponse(http.StatusNotFound, `{"message":"Not Found"}`),
			"https://api.github.com/repos/colitu/linux/releases":             jsonResponse(http.StatusOK, `[{"tag_name":"v1.9.0","prerelease":true,"published_at":"2026-11-21T17:31:33Z"}]`),
			"https://api.github.com/repos/colitu/linux/releases/tags/v1.9.0": jsonResponse(http.StatusOK, `{"tag_name":"v1.9.0","prerelease":true,"assets":[{"browser_download_url":"https://example.com/colitu.tar.gz"}],"published_at":"2026-11-21T17:31:33Z"}`),
		},
	}
	finder := NewAssetFinder("colitu/linux", "latest", false, time.Time{})
	finder.Getter = getter

	assets, err := finder.Find()

	assert.NoErr(t, err)
	assert.Eq(t, []string{"https://example.com/colitu.tar.gz"}, assets)
	assert.Eq(t, "tags/v1.9.0", finder.Tag)
}

func TestAssetFinderGetLatestTagPicksNewestPublished(t *testing.T) {
	getter := &fakeGetter{
		responses: map[string]*http.Response{
			"https://api.github.com/repos/inhere/markview/releases": jsonResponse(http.StatusOK, `[
				{"tag_name":"v1.9.0","prerelease":true,"published_at":"2026-11-21T17:31:33Z"},
				{"tag_name":"v1.10.0-rc.1","prerelease":true,"published_at":"2026-11-22T08:00:00Z"}
			]`),
			"https://api.github.com/repos/inhere/markview/releases/tags/v1.10.0-rc.1": jsonResponse(http.StatusOK, `{"assets":[{"browser_download_url":"https://example.com/rc1.tar.gz"}]}`),
		},
	}
	finder := NewAssetFinder("inhere/markview", "latest", true, time.Time{})
	finder.Getter = getter

	assets, err := finder.Find()

	assert.NoErr(t, err)
	assert.Eq(t, "tags/v1.10.0-rc.1", finder.Tag)
	assert.Eq(t, []string{"https://example.com/rc1.tar.gz"}, assets)
}

// Only a 404 (no stable release) falls back; real API failures still report.
func TestAssetFinderFindKeepsServerErrorForLatest(t *testing.T) {
	getter := &fakeGetter{
		responses: map[string]*http.Response{
			"https://api.github.com/repos/inhere/markview/releases/latest": jsonResponse(http.StatusInternalServerError, `{"message":"boom"}`),
		},
	}
	finder := NewAssetFinder("inhere/markview", "latest", false, time.Time{})
	finder.Getter = getter

	_, err := finder.Find()

	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), "500")
}

func TestAssetFinderErrNoUpgrade(t *testing.T) {
	getter := &fakeGetter{
		responses: map[string]*http.Response{
			"https://api.github.com/repos/inhere/markview/releases/latest": jsonResponse(http.StatusOK, `{"assets":[{"browser_download_url":"https://example.com/tool.tar.gz"}],"created_at":"2026-04-17T00:00:00Z"}`),
		},
	}
	finder := NewAssetFinder("inhere/markview", "latest", false, time.Date(2026, 4, 18, 0, 0, 0, 0, time.UTC))
	finder.Getter = getter

	_, err := finder.Find()
	if err != ErrNoUpgrade {
		t.Fatalf("Find() err = %v, want ErrNoUpgrade", err)
	}
}

func TestAssetFinderGetterRequired(t *testing.T) {
	finder := NewAssetFinder("inhere/markview", "latest", false, time.Time{})
	if _, err := finder.Find(); err == nil {
		t.Fatal("expected getter required error")
	}
	if _, err := finder.FindMatch(); err == nil {
		t.Fatal("expected getter required error for FindMatch")
	}
}

func TestAssetFinderVerboseLogsResponseSummary(t *testing.T) {
	var verbose bytes.Buffer
	origVerboseEnabled := verboseEnabled
	origVerboseWriter := verboseWriter
	defer func() {
		verboseEnabled = origVerboseEnabled
		verboseWriter = origVerboseWriter
	}()
	SetVerbose(true, &verbose)

	getter := &fakeGetter{
		responses: map[string]*http.Response{
			"https://api.github.com/repos/inhere/markview/releases/latest": jsonResponse(http.StatusOK, `{"assets":[{"browser_download_url":"https://example.com/tool.tar.gz"}],"created_at":"2026-04-18T00:00:00Z"}`),
		},
	}
	finder := NewAssetFinder("inhere/markview", "latest", false, time.Time{})
	finder.Getter = getter

	_, err := finder.Find()
	if err != nil {
		t.Fatalf("Find(): %v", err)
	}

	got := verbose.String()
	if !strings.Contains(got, "[verbose] github finder request: https://api.github.com/repos/inhere/markview/releases/latest") {
		t.Fatalf("expected verbose finder request log, got %q", got)
	}
	if !strings.Contains(got, "[verbose] github finder assets: 1") {
		t.Fatalf("expected verbose finder asset count, got %q", got)
	}
}

func TestAssetFinderFindMatchAnchorsPlainTag(t *testing.T) {
	// The older behaviour used strings.Contains, so the first release (which
	// merely embeds the filter text) would win. An anchored prefix must skip it.
	getter := &fakeGetter{
		responses: map[string]*http.Response{
			"https://api.github.com/repos/trycua/cua/releases/tags/cua-driver-rs-v": jsonResponse(http.StatusNotFound, `{"message":"not found"}`),
			"https://api.github.com/repos/trycua/cua/releases?per_page=100&page=1": jsonResponse(http.StatusOK, `[
				{"tag_name":"x-cua-driver-rs-v9.9.9","created_at":"2026-10-06T00:00:00Z","assets":[{"browser_download_url":"https://example.com/wrong.tar.gz"}]},
				{"tag_name":"cua-driver-rs-v0.34.0","created_at":"2026-10-05T00:00:00Z","assets":[{"browser_download_url":"https://example.com/right.tar.gz"}]}
			]`),
		},
	}
	finder := NewAssetFinder("trycua/cua", "tags/cua-driver-rs-v", false, time.Time{})
	finder.Getter = getter

	assets, err := finder.Find()
	if err != nil {
		t.Fatalf("Find() anchored match: %v", err)
	}
	if len(assets) != 1 || assets[0] != "https://example.com/right.tar.gz" {
		t.Fatalf("assets = %#v", assets)
	}
	if finder.ReleaseVersion() != "cua-driver-rs-v0.34.0" {
		t.Fatalf("ReleaseVersion() = %q", finder.ReleaseVersion())
	}
}

func TestAssetFinderFindMatchPatternSkipsExactLookup(t *testing.T) {
	// No releases/tags/<pattern> response is registered: an exact-tag lookup for
	// a pattern would hit fakeGetter's "unexpected url" error, so this also
	// asserts the pattern fast-path.
	getter := &fakeGetter{
		responses: map[string]*http.Response{
			"https://api.github.com/repos/trycua/cua/releases?per_page=100&page=1": jsonResponse(http.StatusOK, `[
				{"tag_name":"nightly-lume-v0.6.2-nightly.20261008","created_at":"2026-10-08T04:59:00Z","assets":[{"browser_download_url":"https://example.com/lume.tar.gz"}]},
				{"tag_name":"cua-driver-rs-v0.34.0","created_at":"2026-10-05T22:30:00Z","assets":[{"browser_download_url":"https://example.com/driver.zip"}]}
			]`),
		},
	}
	finder := NewAssetFinder("trycua/cua", "tags/PRE:cua-driver-rs-v", false, time.Time{})
	finder.Getter = getter

	assets, err := finder.Find()
	if err != nil {
		t.Fatalf("Find() pattern: %v", err)
	}
	if finder.ReleaseVersion() != "cua-driver-rs-v0.34.0" {
		t.Fatalf("ReleaseVersion() = %q", finder.ReleaseVersion())
	}
	if len(assets) != 1 || assets[0] != "https://example.com/driver.zip" {
		t.Fatalf("assets = %#v", assets)
	}
}

func TestAssetFinderFindMatchPrereleaseFallback(t *testing.T) {
	// A product whose every release is marked prerelease must still resolve
	// without -p (monorepos do this to protect the repository-wide Latest).
	getter := &fakeGetter{
		responses: map[string]*http.Response{
			"https://api.github.com/repos/trycua/cua/releases?per_page=100&page=1": jsonResponse(http.StatusOK, `[{"tag_name":"cua-driver-rs-v0.34.0","prerelease":true,"created_at":"2026-10-05T22:30:00Z","assets":[{"browser_download_url":"https://example.com/driver.zip"}]}]`),
		},
	}
	finder := NewAssetFinder("trycua/cua", "tags/PRE:cua-driver-rs-v", false, time.Time{})
	finder.Getter = getter

	assets, err := finder.Find()
	if err != nil {
		t.Fatalf("Find() prerelease fallback: %v", err)
	}
	if len(assets) != 1 || assets[0] != "https://example.com/driver.zip" {
		t.Fatalf("assets = %#v", assets)
	}
}

func TestAssetFinderFindMatchPrefersStableOverPrerelease(t *testing.T) {
	releases := `[
		{"tag_name":"app-v2.0.0-rc1","prerelease":true,"created_at":"2026-10-06T00:00:00Z","assets":[{"browser_download_url":"https://example.com/rc.tar.gz"}]},
		{"tag_name":"app-v1.9.0","prerelease":false,"created_at":"2026-10-01T00:00:00Z","assets":[{"browser_download_url":"https://example.com/stable.tar.gz"}]}
	]`
	// Each Find() needs its own response: a response body can only be read once.
	newGetter := func() *fakeGetter {
		return &fakeGetter{
			responses: map[string]*http.Response{
				"https://api.github.com/repos/acme/app/releases?per_page=100&page=1": jsonResponse(http.StatusOK, releases),
			},
		}
	}

	finder := NewAssetFinder("acme/app", "tags/PRE:app-v", false, time.Time{})
	finder.Getter = newGetter()
	assets, err := finder.Find()
	if err != nil {
		t.Fatalf("Find() stable: %v", err)
	}
	if len(assets) != 1 || assets[0] != "https://example.com/stable.tar.gz" {
		t.Fatalf("expected the stable asset, got %#v", assets)
	}

	// -p takes the newest match, even when it is a prerelease.
	prereleaseFinder := NewAssetFinder("acme/app", "tags/PRE:app-v", true, time.Time{})
	prereleaseFinder.Getter = newGetter()
	assets, err = prereleaseFinder.Find()
	if err != nil {
		t.Fatalf("Find() prerelease: %v", err)
	}
	if len(assets) != 1 || assets[0] != "https://example.com/rc.tar.gz" {
		t.Fatalf("expected the prerelease asset, got %#v", assets)
	}
}

func TestAssetFinderFindMatchReportsNoUpgradeForStaleMatch(t *testing.T) {
	getter := &fakeGetter{
		responses: map[string]*http.Response{
			"https://api.github.com/repos/trycua/cua/releases?per_page=100&page=1": jsonResponse(http.StatusOK, `[{"tag_name":"cua-driver-rs-v0.34.0","created_at":"2026-10-05T00:00:00Z","assets":[]}]`),
		},
	}
	finder := NewAssetFinder("trycua/cua", "tags/PRE:cua-driver-rs-v", false, time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC))
	finder.Getter = getter

	if _, err := finder.Find(); err != ErrNoUpgrade {
		t.Fatalf("Find() err = %v, want ErrNoUpgrade", err)
	}
}

func TestAssetFinderFindMatchStopsPaginatingAfterStableMatch(t *testing.T) {
	// A full 30-item first page with the newest stable driver release on it:
	// resolving must stop here instead of walking the remaining pages of a
	// long monorepo release history. fakeGetter fails on any page=2 URL, so
	// a second request would fail the test.
	var releases []string
	for i := 0; i < releasesPerPage-1; i++ {
		releases = append(releases, fmt.Sprintf(`{"tag_name":"other-v0.1.%d","created_at":"2026-10-01T00:00:00Z","assets":[]}`, i))
	}
	// exactly one full page whose newest stable match is its first entry: the
	// loop cannot end via a short page, so it only stops via the stable-match
	// early exit and must not ask for page 2
	pageOne := fmt.Sprintf(`[{"tag_name":"cua-driver-rs-v0.36.0","created_at":"2026-10-20T08:00:00Z","published_at":"2026-10-20T09:00:00Z","assets":[]},%s]`,
		strings.Join(releases, ","))

	getter := &fakeGetter{
		responses: map[string]*http.Response{
			"https://api.github.com/repos/trycua/cua/releases?per_page=100&page=1": jsonResponse(http.StatusOK, pageOne),
		},
	}
	finder := NewAssetFinder("trycua/cua", "tags/PRE:cua-driver-rs-v", false, time.Time{})
	finder.Getter = getter

	_, err := finder.Find()
	if err != nil {
		t.Fatalf("Find() early stop: %v", err)
	}
	if finder.ReleaseVersion() != "cua-driver-rs-v0.36.0" {
		t.Fatalf("ReleaseVersion() = %q", finder.ReleaseVersion())
	}
	if !finder.ReleasePublishedAt().Equal(time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("ReleasePublishedAt() = %s", finder.ReleasePublishedAt())
	}
}

// releasePage renders one full API page: extra entries first, then filler releases of
// another product that never match the cua-driver-rs filter.
func releasePage(extra ...string) string {
	entries := append([]string{}, extra...)
	for i := len(entries); i < releasesPerPage; i++ {
		entries = append(entries, fmt.Sprintf(`{"tag_name":"other-v0.1.%d","created_at":"2026-09-01T00:00:00Z","assets":[]}`, i))
	}
	return "[" + strings.Join(entries, ",") + "]"
}

// countingGetter serves one canned body per page number and records which pages the
// finder asked for, so a test can assert how far the scan walked.
type countingGetter struct {
	pages map[int]string
	asked []int
}

func (g *countingGetter) Get(rawURL string) (*http.Response, error) {
	page := 1
	if i := strings.Index(rawURL, "&page="); i >= 0 {
		n, err := strconv.Atoi(rawURL[i+len("&page="):])
		if err != nil {
			return nil, fmt.Errorf("bad page in %s: %w", rawURL, err)
		}
		page = n
	}
	g.asked = append(g.asked, page)
	body, ok := g.pages[page]
	if !ok {
		return nil, fmt.Errorf("unexpected url: %s", rawURL)
	}
	return jsonResponse(http.StatusOK, body), nil
}

func TestAssetFinderFindMatchStopsAfterLookaheadForPrereleaseOnlyProduct(t *testing.T) {
	// trycua/cua shape: every cua-driver-rs release is marked prerelease and the
	// repository carries 1259 releases over 13 pages. Two pages may be requested at
	// most: the one holding the newest match and one page of stable lookahead.
	getter := &countingGetter{pages: map[int]string{
		1: releasePage(
			`{"tag_name":"cua-driver-rs-v0.73.0","prerelease":true,"created_at":"2026-12-01T00:00:00Z","assets":[{"browser_download_url":"https://example.com/newest.zip"}]}`,
			`{"tag_name":"cua-driver-rs-v0.72.0","prerelease":true,"created_at":"2026-11-30T00:00:00Z","assets":[]}`,
		),
		2: releasePage(`{"tag_name":"cua-driver-rs-v0.62.1","prerelease":true,"created_at":"2026-11-01T00:00:00Z","assets":[]}`),
		3: releasePage(),
	}}
	finder := NewAssetFinder("trycua/cua", "tags/PRE:cua-driver-rs-v", false, time.Time{})
	finder.Getter = getter

	assets, err := finder.Find()
	if err != nil {
		t.Fatalf("Find() prerelease-only lookahead: %v", err)
	}
	if finder.ReleaseVersion() != "cua-driver-rs-v0.73.0" {
		t.Fatalf("ReleaseVersion() = %q", finder.ReleaseVersion())
	}
	if len(assets) != 1 || assets[0] != "https://example.com/newest.zip" {
		t.Fatalf("assets = %#v", assets)
	}
	if fmt.Sprint(getter.asked) != "[1 2]" {
		t.Fatalf("requested pages = %v, want [1 2]", getter.asked)
	}
}

func TestAssetFinderFindMatchPrefersStableFoundInLookahead(t *testing.T) {
	getter := &countingGetter{pages: map[int]string{
		1: releasePage(`{"tag_name":"app-v2.0.0-rc1","prerelease":true,"created_at":"2026-10-06T00:00:00Z","assets":[{"browser_download_url":"https://example.com/rc.tar.gz"}]}`),
		2: releasePage(`{"tag_name":"app-v1.9.0","prerelease":false,"created_at":"2026-10-01T00:00:00Z","assets":[{"browser_download_url":"https://example.com/stable.tar.gz"}]}`),
	}}
	finder := NewAssetFinder("acme/app", "tags/PRE:app-v", false, time.Time{})
	finder.Getter = getter

	assets, err := finder.Find()
	if err != nil {
		t.Fatalf("Find() stable lookahead: %v", err)
	}
	if finder.ReleaseVersion() != "app-v1.9.0" {
		t.Fatalf("ReleaseVersion() = %q, want the stable release", finder.ReleaseVersion())
	}
	if len(assets) != 1 || assets[0] != "https://example.com/stable.tar.gz" {
		t.Fatalf("assets = %#v", assets)
	}
	if fmt.Sprint(getter.asked) != "[1 2]" {
		t.Fatalf("requested pages = %v, want [1 2]", getter.asked)
	}
}

func TestAssetFinderFindMatchStableBeyondLookaheadUsesNewestMatch(t *testing.T) {
	// A stable release that only shows up on page 3 is out of reach by design: the
	// scan is bounded, so the newest match wins. Documents the trade-off.
	getter := &countingGetter{pages: map[int]string{
		1: releasePage(`{"tag_name":"app-v3.0.0-rc1","prerelease":true,"created_at":"2026-10-06T00:00:00Z","assets":[{"browser_download_url":"https://example.com/rc.tar.gz"}]}`),
		2: releasePage(),
		3: releasePage(`{"tag_name":"app-v2.9.0","prerelease":false,"created_at":"2026-09-01T00:00:00Z","assets":[{"browser_download_url":"https://example.com/stable.tar.gz"}]}`),
	}}
	finder := NewAssetFinder("acme/app", "tags/PRE:app-v", false, time.Time{})
	finder.Getter = getter

	assets, err := finder.Find()
	if err != nil {
		t.Fatalf("Find() beyond lookahead: %v", err)
	}
	if finder.ReleaseVersion() != "app-v3.0.0-rc1" {
		t.Fatalf("ReleaseVersion() = %q, want the newest match", finder.ReleaseVersion())
	}
	if len(assets) != 1 || assets[0] != "https://example.com/rc.tar.gz" {
		t.Fatalf("assets = %#v", assets)
	}
	if fmt.Sprint(getter.asked) != "[1 2]" {
		t.Fatalf("requested pages = %v, want [1 2] (page 3 must not be fetched)", getter.asked)
	}
}

func TestResolveReleaseReportsPublishedOrCreatedTime(t *testing.T) {
	getRelease := func(body string) HTTPGetter {
		return HTTPGetterFunc(func(url string) (*http.Response, error) {
			return jsonResponse(http.StatusOK, body), nil
		})
	}

	resolved, err := ResolveRelease("acme/app", "PRE:app-v", false, getRelease(
		`[{"tag_name":"app-v2.0.0","created_at":"2026-04-20T10:00:00Z","published_at":"2026-04-21T12:00:00Z","assets":[]}]`))
	if err != nil {
		t.Fatalf("ResolveRelease(): %v", err)
	}
	if resolved.Tag != "app-v2.0.0" || !resolved.PublishedAt.Equal(time.Date(2026, 4, 21, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("resolved = %#v", resolved)
	}

	// a drafted-only publish history falls back to created_at
	resolved, err = ResolveRelease("acme/app", "PRE:app-v", false, getRelease(
		`[{"tag_name":"app-v2.0.1","created_at":"2026-04-22T10:00:00Z","assets":[]}]`))
	if err != nil {
		t.Fatalf("ResolveRelease(): %v", err)
	}
	if !resolved.PublishedAt.Equal(time.Date(2026, 4, 22, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("resolved = %#v", resolved)
	}
}
