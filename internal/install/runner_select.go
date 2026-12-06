package install

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/gookit/goutil/x/ccolor"
	"github.com/inherelab/eget/internal/filekind"
	storepkg "github.com/inherelab/eget/internal/installed"
	"github.com/inherelab/eget/internal/platform"
)

func (r *InstallRunner) resolveVersionFallback(finder Finder, detector Detector, opts Options, originalErr error) (string, []string, error) {
	if opts.FallbackVersions <= 0 || !isAssetSelectionMiss(originalErr) {
		return "", nil, nil
	}
	fallback, ok := finder.(VersionFallbackFinder)
	if !ok {
		return "", nil, nil
	}
	groups, err := fallback.FallbackVersionAssets(opts.FallbackVersions)
	if err != nil {
		return "", nil, err
	}
	for _, assets := range groups {
		url, candidates, err := detector.Detect(assets)
		if len(candidates) == 0 && err == nil {
			return url, assets, nil
		}
	}
	return "", nil, nil
}

func isAssetSelectionMiss(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.HasPrefix(msg, "asset `") || msg == "no candidates found"
}

func selectedFileName(url string, file ExtractedFile) string {
	if file.ArchiveName != "" {
		return file.ArchiveName
	}
	if file.Name != "" {
		return file.Name
	}
	return path.Base(url)
}

func (r *InstallRunner) resolveCandidate(target string, candidates []string, opts Options, releaseVersion string) (string, error) {
	if selected := uniqueCandidateForName(candidates, opts.Name); selected != "" {
		return selected, nil
	}
	if selected, ok := autoSelectAssetCandidate(candidates, opts); ok {
		return selected, nil
	}

	previousAssets, _, _ := r.loadInstalled()
	previousAsset := previousAssets[storepkg.NormalizeRepoName(target)]
	_, selectionArch := selectionPlatform(opts)
	if previousAsset != "" {
		if selected := uniqueCandidateForPreviousAsset(candidates, previousAsset); selected != "" {
			return selected, nil
		}
		for _, candidate := range candidates {
			if path.Base(candidate) == previousAsset {
				if r.Stderr != nil {
					ccolor.Fprintf(r.Stderr, "<yellow>Warning: using previous selection '%s' as fallback</>\n", previousAsset)
				}
				return candidate, nil
			}
		}
	}

	if opts.SelectFirst {
		return candidates[0], nil
	}
	if r.Prompt == nil {
		return "", fmt.Errorf("%d candidates found for asset chain: %s", len(candidates), strings.Join(candidateBaseNames(candidates), ", "))
	}

	choices := make([]string, len(candidates))
	for i, candidate := range candidates {
		choices[i] = path.Base(candidate)
		if decoded, err := url.PathUnescape(choices[i]); err == nil {
			choices[i] = decoded
		}
	}
	choice, err := r.Prompt(candidatePromptTitle(releaseVersion), "Filter assets", choices, defaultCandidateIndex(choices, previousAsset, selectionArch))
	if err != nil {
		return "", err
	}
	if choice < 0 || choice >= len(candidates) {
		return "", fmt.Errorf("selection %d is out of bounds", choice)
	}
	return candidates[choice], nil
}

// defaultCandidateIndex picks what the prompt pre-selects: the asset installed last time when
// it is still on offer, otherwise the best installable candidate — one built for this
// architecture first, then an architecture-neutral one, then anything eget can unpack.
// Pressing Enter then never lands on a release manifest (releases.win.json), on another
// architecture's build, or on a package format eget cannot handle, which is what choices[0] used
// to be on repositories that publish those first.
func defaultCandidateIndex(choices []string, previous, goarch string) int {
	if previous != "" {
		for i, choice := range choices {
			if choice == previous {
				return i
			}
		}
	}

	wantArch := archAliases(goarch)
	targetArch, neutral, anyInstallable := -1, -1, -1
	for i, choice := range choices {
		if !isInstallableAssetName(choice) {
			continue
		}
		if anyInstallable < 0 {
			anyInstallable = i
		}
		tokens := platformTokens(choice)
		if len(wantArch) > 0 && platform.HasAnyToken(tokens, wantArch...) {
			targetArch = i
			break
		}
		if neutral < 0 && !platform.HasAnyToken(tokens, platform.ArchTokens()...) {
			neutral = i
		}
	}
	switch {
	case targetArch >= 0:
		return targetArch
	case neutral >= 0:
		return neutral
	case anyInstallable >= 0:
		return anyInstallable
	default:
		return 0
	}
}

// isInstallableAssetName reports whether eget can unpack or run the asset: an archive it has an
// extractor for, or an executable / installer. Manifests, checksums, signatures and packaging
// formats it cannot handle (.nupkg) are not.
func isInstallableAssetName(name string) bool {
	if filekind.ClassifyAsset(name) != filekind.AssetInstallable {
		return false
	}
	if filekind.IsArchiveFold(name, filekind.ExtSetExtractor) {
		return true
	}
	return filekind.IsExecutableFold(name) || filekind.IsInstallerFold(name)
}

func candidateBaseNames(candidates []string) []string {
	names := make([]string, len(candidates))
	for i, candidate := range candidates {
		name := path.Base(candidate)
		if decoded, err := url.PathUnescape(name); err == nil {
			name = decoded
		}
		names[i] = name
	}
	return names
}

func promptReleaseVersion(finder Finder) string {
	versioned, ok := finder.(versionedFinder)
	if !ok {
		return ""
	}
	return versioned.ReleaseVersion()
}

func candidatePromptTitle(version string) string {
	version = strings.TrimSpace(version)
	if version == "" {
		return "Select package resource"
	}
	return "Select package resource " + version
}

func uniqueCandidateForName(candidates []string, name string) string {
	hint := normalizedAssetNameHint(name)
	if hint == "" {
		return ""
	}

	match := ""
	for _, candidate := range candidates {
		if !assetBaseMatchesName(path.Base(candidate), hint) {
			continue
		}
		if match != "" {
			return ""
		}
		match = candidate
	}
	return match
}

func uniqueCandidateForPreviousAsset(candidates []string, previous string) string {
	previousSignature := assetSelectionSignature(previous)
	if previousSignature == "" {
		return ""
	}
	match := ""
	for _, candidate := range candidates {
		if assetSelectionSignature(path.Base(candidate)) != previousSignature {
			continue
		}
		if match != "" {
			return ""
		}
		match = candidate
	}
	return match
}

func assetSelectionSignature(name string) string {
	tokens := platformTokens(name)
	kept := make([]string, 0, len(tokens))
	seen := make(map[string]bool, len(tokens))
	edges := assetSelectionVersionEdges(name)
	for _, token := range tokens {
		if token == "" || isAssetSelectionVersionToken(token, edges) {
			continue
		}
		if seen[token] {
			continue
		}
		seen[token] = true
		kept = append(kept, token)
	}
	return strings.Join(kept, "\x00")
}

type assetVersionEdges struct {
	start map[string]bool
	end   map[string]bool
}

var assetVersionPattern = regexp.MustCompile(`v?\d+(?:[._]\d+)+`)

func assetSelectionVersionEdges(name string) assetVersionEdges {
	edges := assetVersionEdges{
		start: map[string]bool{},
		end:   map[string]bool{},
	}
	for _, match := range assetVersionPattern.FindAllString(strings.ToLower(name), -1) {
		parts := strings.FieldsFunc(match, func(r rune) bool {
			return r == '.' || r == '_'
		})
		if len(parts) == 0 {
			continue
		}
		edges.start[parts[0]] = true
		edges.end[parts[len(parts)-1]] = true
	}
	return edges
}

func isAssetSelectionVersionToken(token string, edges assetVersionEdges) bool {
	if versionTokenPattern.MatchString(token) {
		return true
	}
	for first := range edges.start {
		if strings.HasSuffix(token, "_"+first) {
			return true
		}
	}
	for last := range edges.end {
		if strings.HasPrefix(token, last+"_") {
			return true
		}
	}
	return false
}

func normalizedAssetNameHint(name string) string {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		return ""
	}
	for _, suffix := range filekind.ExtSetExecutable {
		name = strings.TrimSuffix(name, suffix)
	}
	return name
}

func assetBaseMatchesName(base, hint string) bool {
	base = strings.ToLower(base)
	if base == hint {
		return true
	}
	if len(base) <= len(hint) || !strings.HasPrefix(base, hint) {
		return false
	}
	switch base[len(hint)] {
	case '-', '_', '.':
		return true
	default:
		return false
	}
}

func (r *InstallRunner) resolveExtractedFile(candidates []ExtractedFile, opts Options) (ExtractedFile, bool, error) {
	goos, goarch := selectionPlatform(opts)
	if selected, ok := autoSelectExtractedFile(candidates, goos, goarch); ok {
		if r.Stderr != nil {
			ccolor.Fprintf(r.Stderr, "🪄 <yellow>Auto-selected extracted file '%s' for %s/%s</>\n", selected.ArchiveName, goos, goarch)
		}
		return selected, false, nil
	}

	if r.Prompt == nil {
		return ExtractedFile{}, false, fmt.Errorf("%d candidates for target found", len(candidates))
	}
	choices := make([]string, len(candidates)+1)
	for i := range candidates {
		choices[i] = candidates[i].String()
	}
	choices[len(candidates)] = "all"
	choice, err := r.Prompt("Select extracted file", "Filter files", choices, 0)
	if err != nil {
		return ExtractedFile{}, false, err
	}
	if choice == len(candidates) {
		return ExtractedFile{}, true, nil
	}
	if choice < 0 || choice >= len(candidates) {
		return ExtractedFile{}, false, fmt.Errorf("selection %d is out of bounds", choice)
	}
	return candidates[choice], false, nil
}
