package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/inherelab/eget/internal/filter"
)

var verboseWriter io.Writer = os.Stderr
var verboseEnabled bool

func SetVerbose(enabled bool, writer io.Writer) {
	verboseEnabled = enabled
	if writer == nil {
		verboseWriter = io.Discard
		return
	}
	verboseWriter = writer
}

type HTTPGetter interface {
	Get(url string) (*http.Response, error)
}

// HTTPGetterFunc adapts a plain function to HTTPGetter.
type HTTPGetterFunc func(url string) (*http.Response, error)

func (f HTTPGetterFunc) Get(url string) (*http.Response, error) {
	return f(url)
}

type Finder interface {
	Find() ([]string, error)
}

type releaseAsset struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Size        int64     `json:"size"`
	UpdatedAt   time.Time `json:"updated_at"`
	Digest      string    `json:"digest"`
	DownloadURL string    `json:"browser_download_url"`
}

type Release struct {
	Assets []releaseAsset `json:"assets"`

	Prerelease bool      `json:"prerelease"`
	Tag        string    `json:"tag_name"`
	CreatedAt  time.Time `json:"created_at"`
	// PublishedAt is the release publish time when the API returns one; a
	// drafted release lists created_at only.
	PublishedAt time.Time `json:"published_at"`
}

type Error struct {
	Code   int
	Status string
	Body   []byte
	URL    string
}

type errResponse struct {
	Message string `json:"message"`
	Doc     string `json:"documentation_url"`
}

func (e *Error) Error() string {
	var msg errResponse
	_ = json.Unmarshal(e.Body, &msg)

	if e.Code == http.StatusForbidden {
		return fmt.Sprintf("%s: %s: %s", e.Status, msg.Message, msg.Doc)
	}
	return fmt.Sprintf("%s (URL: %s)", e.Status, e.URL)
}

type AssetFinder struct {
	Repo       string
	Tag        string
	Prerelease bool
	MinTime    time.Time
	Getter     HTTPGetter
	tag        string
	published  time.Time
	created    time.Time
	assets     map[string]releaseAsset
}

var ErrNoUpgrade = errors.New("requested release is not more recent than current version")

func NewAssetFinder(repo, tag string, prerelease bool, minTime time.Time) *AssetFinder {
	return &AssetFinder{
		Repo:       repo,
		Tag:        tag,
		Prerelease: prerelease,
		MinTime:    minTime,
	}
}

// releasesPerPage is the page size for the release-scan pagination: the API
// caps per_page at 100, and larger pages dramatically cut the request count
// for monorepos with long release histories (e.g. 27 pages of 30 become 3).
const releasesPerPage = 100

// matchLookaheadPages bounds how many pages past the first matching one the scan
// keeps looking for a stable release. Releases are listed newest-first, so every
// later page holds older tags: a product that only ever publishes prereleases (the
// usual shape inside a monorepo, e.g. trycua/cua with 1259 releases / 13 pages)
// would otherwise walk its whole history just to find out that no stable exists.
// One extra page keeps "prefer a stable release" meaningful for the common case
// where a product ships both kinds side by side.
const matchLookaheadPages = 1

func (f *AssetFinder) Find() ([]string, error) {
	if f.Getter == nil {
		return nil, fmt.Errorf("github getter is required")
	}
	// A tag pattern never names a concrete release, so skip the exact-tag
	// lookup and go straight to the release scan.
	if filter.IsPattern(strings.TrimSpace(strings.TrimPrefix(f.Tag, "tags/"))) {
		return f.FindMatch()
	}
	if f.Prerelease && f.Tag == "latest" {
		tag, err := f.getLatestTag()
		if err != nil {
			return nil, err
		}
		f.Tag = fmt.Sprintf("tags/%s", tag)
	}

	url := fmt.Sprintf("https://api.github.com/repos/%s/releases/%s", f.Repo, f.Tag)
	verbosef("github finder request: %s", url)
	resp, err := f.Getter.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(f.Tag, "tags/") && resp.StatusCode == http.StatusNotFound {
			return f.FindMatch()
		}
		// A repository that publishes prereleases only has no latest release, so
		// /releases/latest answers 404. Resolve its newest release instead of
		// failing the install; the resolved tag keeps the tags/ prefix so a
		// missing tag still falls through to the release scan above.
		if f.Tag == "latest" && resp.StatusCode == http.StatusNotFound {
			tag, tagErr := f.getLatestTag()
			if tagErr != nil {
				return nil, tagErr
			}
			verbosef("github finder: no stable latest release, using %s", tag)
			f.Tag = fmt.Sprintf("tags/%s", tag)
			return f.Find()
		}
		return nil, &Error{Status: resp.Status, Code: resp.StatusCode, Body: body, URL: url}
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	verbosef("github finder response: %s", truncateBody(body))

	var release Release
	if err := json.Unmarshal(body, &release); err != nil {
		return nil, err
	}
	f.tag = release.Tag

	if release.CreatedAt.Before(f.MinTime) {
		return nil, ErrNoUpgrade
	}

	f.storeReleaseAssets(release.Assets)
	assets := releaseAssetURLs(release.Assets)
	verbosef("github finder assets: %d", len(assets))

	return assets, nil
}

func (f *AssetFinder) ReleaseVersion() string {
	return f.tag
}

// ReleasePublishedAt reports when the resolved release was published, falling
// back to its creation time when the API did not list a publish time.
func (f *AssetFinder) ReleasePublishedAt() time.Time {
	if f.published.IsZero() {
		return f.created
	}
	return f.published
}

// ResolveTag resolves a tag, or a tag pattern, to a concrete release tag. An
// empty tag resolves the repository's latest release and a pattern resolves the
// newest matching release, so callers such as `query` accept the same tag
// grammar as an install without selecting an asset.
func ResolveTag(repo, tag string, prerelease bool, getter HTTPGetter) (string, error) {
	resolved, err := ResolveRelease(repo, tag, prerelease, getter)
	if err != nil {
		return "", err
	}
	return resolved.Tag, nil
}

// ResolveRelease resolves a tag, or a tag pattern, to a concrete release and
// also reports when the matched release was published (falling back to the
// release creation time when GitHub does not list a publish time).
func ResolveRelease(repo, tag string, prerelease bool, getter HTTPGetter) (ResolvedRelease, error) {
	finder := NewAssetFinder(repo, finderTag(tag), prerelease, time.Time{})
	finder.Getter = getter
	if _, err := finder.Find(); err != nil {
		return ResolvedRelease{}, err
	}
	resolved := finder.ReleaseVersion()
	if resolved == "" {
		return ResolvedRelease{}, fmt.Errorf("no matching tag for '%s'", strings.TrimSpace(tag))
	}
	return ResolvedRelease{Tag: resolved, PublishedAt: finder.ReleasePublishedAt()}, nil
}

// ResolvedRelease is a release picked by tag resolution: the concrete tag and
// when it was published.
type ResolvedRelease struct {
	Tag         string
	PublishedAt time.Time
}

func finderTag(tag string) string {
	tag = strings.TrimSpace(tag)
	if tag == "" || tag == "latest" {
		return "latest"
	}
	return "tags/" + tag
}

// tagMatcher turns a parsed filter into the tag predicate: REG: keeps the user
// regex, plain and PRE: match as an anchored case-insensitive prefix and SUF: as
// a case-insensitive suffix.
func tagMatcher(spec filter.Spec) func(string) bool {
	switch spec.Kind {
	case filter.KindRegex:
		return spec.Regex.MatchString
	case filter.KindSuffix:
		return spec.SuffixRegex().MatchString
	default:
		return spec.PrefixRegex().MatchString
	}
}

// FindMatch scans releases newest-first and returns the first whose tag
// satisfies the filter. Unlike a plain substring match, a bare filter anchors
// at the tag prefix so it cannot select an unrelated product's release inside a
// monorepo.
//
// A stable tag is preferred. When only prerelease tags match — common when a
// monorepo marks each product release prerelease so the repository-wide Latest
// pointer does not jump between products — the newest prerelease is used.
//
// The scan stops at a stable match, and also matchLookaheadPages after the first
// match of any kind, so a prerelease-only product costs two requests instead of a
// walk over its whole release history.
func (f *AssetFinder) FindMatch() ([]string, error) {
	if f.Getter == nil {
		return nil, fmt.Errorf("github getter is required")
	}
	raw := strings.TrimPrefix(f.Tag, "tags/")
	spec, err := filter.Parse(strings.TrimSpace(raw))
	if err != nil {
		if re, ok := filter.RegexErrorOf(err); ok {
			return nil, fmt.Errorf("invalid tag regex %q: %w", re.Expr, re.Err)
		}
		return nil, err
	}
	matcher := tagMatcher(spec)

	var newestAny, newestStable *Release
	staleMatch := false
	// page of the first match of any kind: the stable-release lookahead counts from here
	firstMatchPage := 0

	for page := 1; ; page++ {
		url := fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=%d&page=%d", f.Repo, releasesPerPage, page)
		verbosef("github finder fallback request: %s", url)
		resp, err := f.Getter.Get(url)
		if err != nil {
			return nil, err
		}

		if resp.StatusCode != http.StatusOK {
			body, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil {
				return nil, err
			}
			return nil, &Error{Status: resp.Status, Code: resp.StatusCode, Body: body, URL: url}
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		verbosef("github finder fallback response: %s", truncateBody(body))

		var releases []Release
		if err := json.Unmarshal(body, &releases); err != nil {
			return nil, err
		}

		for i := range releases {
			r := releases[i]
			if !matcher(r.Tag) {
				continue
			}
			if !f.MinTime.IsZero() && r.CreatedAt.Before(f.MinTime) {
				staleMatch = true
				continue
			}
			if newestAny == nil {
				candidate := r
				newestAny = &candidate
			}
			if !r.Prerelease && newestStable == nil {
				candidate := r
				newestStable = &candidate
			}
		}

		if len(releases) < releasesPerPage {
			break
		}
		// Releases are listed newest-first: once a stable match is on record
		// (or any match, when prereleases are selected) no later page can
		// hold a newer one, so stop paginating instead of walking the whole
		// monorepo release history every check.
		if newestStable != nil || (f.Prerelease && newestAny != nil) {
			break
		}
		// Only prereleases matched so far: look a bounded number of pages further
		// for a stable one, then accept the newest match. Without this a
		// prerelease-only product costs one request per page of its whole history.
		if firstMatchPage == 0 && newestAny != nil {
			firstMatchPage = page
		}
		if firstMatchPage > 0 && page >= firstMatchPage+matchLookaheadPages {
			verbosef("github finder: no stable match within %d page(s) of %q; stopping the scan", matchLookaheadPages, newestAny.Tag)
			break
		}
	}

	chosen := newestAny
	if !f.Prerelease && newestStable != nil {
		chosen = newestStable
	}
	if chosen == nil {
		if staleMatch {
			return nil, ErrNoUpgrade
		}
		return nil, fmt.Errorf("no matching tag for '%s'", raw)
	}
	if !f.Prerelease && newestStable == nil {
		verbosef("github finder: only prerelease tags match %q; using %s", raw, chosen.Tag)
	}

	f.tag = chosen.Tag
	f.published = chosen.PublishedAt
	f.created = chosen.CreatedAt
	f.storeReleaseAssets(chosen.Assets)
	return releaseAssetURLs(chosen.Assets), nil
}

func (f *AssetFinder) getLatestTag() (string, error) {
	if f.Getter == nil {
		return "", fmt.Errorf("github getter is required")
	}
	url := fmt.Sprintf("https://api.github.com/repos/%s/releases", f.Repo)
	verbosef("github prerelease request: %s", url)
	resp, err := f.Getter.Get(url)
	if err != nil {
		return "", fmt.Errorf("pre-release finder: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("pre-release finder: %w", err)
	}
	verbosef("github prerelease response: %s", truncateBody(body))

	var releases []Release
	if err := json.Unmarshal(body, &releases); err != nil {
		return "", fmt.Errorf("pre-release finder: %w", err)
	}

	if len(releases) == 0 {
		return "", fmt.Errorf("no releases found")
	}

	// The API lists releases by created_at, which is not the publish order: a
	// release drafted early and published later would look older.
	newest := releases[0]
	for _, release := range releases[1:] {
		if release.PublishedAt.After(newest.PublishedAt) {
			newest = release
		}
	}
	return newest.Tag, nil
}

func releaseAssetURLs(items []releaseAsset) []string {
	assets := make([]string, 0, len(items))
	for _, a := range items {
		assets = append(assets, a.DownloadURL)
	}
	return assets
}

func (f *AssetFinder) storeReleaseAssets(items []releaseAsset) {
	f.assets = make(map[string]releaseAsset, len(items))
	for _, item := range items {
		if item.DownloadURL != "" {
			f.assets[item.DownloadURL] = item
		}
	}
}

func (f *AssetFinder) AssetMetadata(url string) (id, size int64, updatedAt time.Time, digest string, ok bool) {
	if f == nil || f.assets == nil {
		return 0, 0, time.Time{}, "", false
	}
	asset, ok := f.assets[url]
	if !ok {
		return 0, 0, time.Time{}, "", false
	}
	return asset.ID, asset.Size, asset.UpdatedAt, asset.Digest, true
}

type SourceFinder struct {
	Tool string
	Repo string
	Tag  string
}

func NewSourceFinder(repo, tag, tool string) *SourceFinder {
	return &SourceFinder{Repo: repo, Tag: tag, Tool: tool}
}

func (f *SourceFinder) Find() ([]string, error) {
	return []string{fmt.Sprintf("https://github.com/%s/tarball/%s/%s.tar.gz", f.Repo, f.Tag, f.Tool)}, nil
}

func verbosef(format string, args ...any) {
	if !verboseEnabled || verboseWriter == nil {
		return
	}
	fmt.Fprintf(verboseWriter, "[verbose] "+format+"\n", args...)
}

func truncateBody(body []byte) string {
	const limit = 240
	text := strings.TrimSpace(string(body))
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "...(truncated)"
}

func VerboseEnabledForTest() bool {
	return verboseEnabled
}
