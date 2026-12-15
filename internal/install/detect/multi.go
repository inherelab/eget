package detect

import (
	"fmt"
	"path"
)

// MultiDetector reports every installable asset a detector keeps instead of
// converging to one. `download --all-assets` consumes it.
type MultiDetector interface {
	DetectAll(assets []string) ([]string, error)
}

// DetectAll keeps every asset the filter matches. An exclusion filter keeps
// every asset it does not match, mirroring Detect's predicate.
func (a *assetDetector) DetectAll(assets []string) ([]string, error) {
	candidates := make([]string, 0, len(assets))
	for _, asset := range assets {
		if isReleaseMetadataAsset(asset) {
			continue
		}
		matched := a.matches(path.Base(asset))
		if a.Anti {
			matched = !matched
		}
		if matched {
			candidates = append(candidates, asset)
		}
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("asset `%s` not found", a.Asset)
	}
	return candidates, nil
}

// DetectAll keeps only assets whose name matches both the target OS and the
// target arch. Unlike Detect it never falls back to os-only or every asset, and
// it does not converge through priority or libc preference: the batch caller
// asked for all of them.
func (d *systemDetector) DetectAll(assets []string) ([]string, error) {
	matches := make([]string, 0, len(assets))
	for _, asset := range SelectableReleaseAssets(assets) {
		osMatch, _ := d.Os.Match(asset)
		if osMatch && d.Arch.Match(asset) {
			matches = append(matches, asset)
		}
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("no assets match %s/%s", d.Os.name, d.Arch.name)
	}
	return matches, nil
}

// DetectAll backs `--system all`: every installable asset left by the filters.
func (a *allDetector) DetectAll(assets []string) ([]string, error) {
	selectable := SelectableReleaseAssets(assets)
	if len(selectable) == 0 {
		return nil, fmt.Errorf("no installable assets found")
	}
	return selectable, nil
}

// DetectAll applies every asset filter in order (no early single-hit return)
// and hands the survivors to the system detector.
func (dc *detectorChain) DetectAll(assets []string) ([]string, error) {
	for _, d := range dc.detectors {
		multi, ok := d.(MultiDetector)
		if !ok {
			return nil, fmt.Errorf("detector does not support selecting all assets")
		}
		next, err := multi.DetectAll(assets)
		if err != nil {
			return nil, err
		}
		assets = next
	}
	multi, ok := dc.system.(MultiDetector)
	if !ok {
		return nil, fmt.Errorf("system detector does not support selecting all assets")
	}
	return multi.DetectAll(assets)
}
