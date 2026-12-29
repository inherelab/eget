package install

import (
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"

	"github.com/gookit/goutil/x/ccolor"
	"github.com/inherelab/eget/internal/source/urltemplate"
)

type RunResult struct {
	URL            string
	Tool           string
	Asset          string
	AssetID        int64
	AssetSize      int64
	AssetUpdatedAt time.Time
	AssetDigest    string
	ExtractedFiles []string
	IsGUI          bool
	InstallMode    string
	InstallerFile  string
	Version        string
}

type Runner interface {
	Run(target string, opts Options) (RunResult, error)
}

type versionedFinder interface {
	ReleaseVersion() string
}

type assetMetadataFinder interface {
	AssetMetadata(url string) (id, size int64, updatedAt time.Time, digest string, ok bool)
}

// PromptFunc asks the user to pick one of choices. defaultIndex is the entry the prompt
// pre-selects: the asset installed last time when it is still offered, otherwise the first
// candidate eget can actually install, so pressing Enter never lands on a release manifest or
// another architecture's build.
type PromptFunc func(title, filterPrompt string, choices []string, defaultIndex int) (int, error)
type ConfirmFunc func(file string) (bool, error)

type InstallRunner struct {
	Service                *Service
	InstalledLoad          func() (map[string]string, map[string]string, error)
	Prompt                 PromptFunc
	ConfirmLaunchInstaller ConfirmFunc
	InstallerLauncher      InstallerLauncher
	AssetRunner            func(path string, args []string, stdout, stderr io.Writer) error
	Stdout                 io.Writer
	Stderr                 io.Writer
}

type directAllExtractorWithOptions interface {
	ExtractAllToWithOptions(io.ReadSeeker, int64, string, ArchiveExtractOptions) ([]string, error)
}

func NewRunner(service *Service) *InstallRunner {
	return &InstallRunner{
		Service:                service,
		ConfirmLaunchInstaller: defaultConfirmLaunchInstaller,
		InstallerLauncher:      DefaultInstallerLauncher{},
		Stdout:                 os.Stdout,
		Stderr:                 os.Stderr,
	}
}

// ListAssetCandidates resolves the matching asset URLs for a target without
// downloading anything. The console uses it to offer an explicit choice when
// several assets match and no rule can pick one.
func (r *InstallRunner) ListAssetCandidates(target string, opts Options) ([]string, error) {
	if r.Service == nil {
		return nil, fmt.Errorf("install service is required")
	}
	finder, _, err := r.Service.SelectFinder(target, &opts)
	if err != nil {
		return nil, err
	}
	assets, err := finder.Find()
	if err != nil {
		return nil, err
	}
	detector, err := r.Service.SelectDetector(&opts)
	if err != nil {
		return nil, err
	}
	_, candidates, detectErr := detector.Detect(assets)
	if len(candidates) == 0 && detectErr != nil {
		return nil, detectErr
	}
	return candidates, nil
}

func (r *InstallRunner) Run(target string, opts Options) (RunResult, error) {
	if r.Service == nil {
		return RunResult{}, fmt.Errorf("install service is required")
	}
	if err := opts.contextErr(); err != nil {
		return RunResult{}, err
	}

	output := r.Stdout
	if output == nil {
		output = io.Discard
	}
	if opts.Quiet {
		output = io.Discard
	}

	finder, tool, assets, err := r.openTarget(target, &opts, output)
	if err != nil {
		return RunResult{}, err
	}

	detector, err := r.Service.SelectDetector(&opts)
	if err != nil {
		return RunResult{}, err
	}

	url, candidates, err := detector.Detect(assets)
	if len(candidates) != 0 && err != nil {
		url, err = r.resolveCandidate(target, candidates, opts, promptReleaseVersion(finder))
		if err != nil {
			return RunResult{}, err
		}
	} else if len(candidates) == 0 && err != nil {
		fallbackURL, fallbackAssets, fallbackErr := r.resolveVersionFallback(finder, detector, opts, err)
		if fallbackErr != nil {
			return RunResult{}, fallbackErr
		}
		if fallbackURL == "" {
			return RunResult{}, err
		}
		url = fallbackURL
		assets = fallbackAssets
	} else if err != nil {
		return RunResult{}, err
	}
	result, err := r.runAssetURL(finder, tool, url, assets, opts, output)
	if err != nil {
		return RunResult{}, err
	}
	warnUnmatchedRenamePatterns(r.Stderr, opts.RenameFiles, result.ExtractedFiles)
	return result, nil
}

// openTarget resolves the finder and its asset list and prints the operation banner.
func (r *InstallRunner) openTarget(target string, opts *Options, output io.Writer) (Finder, string, []string, error) {
	finder, tool, err := r.Service.SelectFinder(target, opts)
	if err != nil {
		return nil, "", nil, err
	}
	if opts.CacheName == "" {
		opts.CacheName = tool
	}
	targetKind := DetectTargetKind(target)
	ccolor.Fprintf(output, "🚀 %s <info>%s</> from <info>%s</>%s\n", operationDisplayName(opts.Operation), target, TargetKindDisplayName(targetKind), versionDisplaySuffix(*opts))
	assets, err := finder.Find()
	if err != nil {
		return nil, "", nil, err
	}
	if templateFinder, ok := finder.(*urltemplate.Finder); ok {
		opts.URLTemplate.ResolvedVersion = templateFinder.Version
		opts.URLTemplate.ResolvedVars = templateFinder.Vars()
		opts.CacheVersion = templateFinder.Version
	}
	verbosef("finder assets: %d", len(assets))
	return finder, tool, assets, nil
}

// pureDownload reports whether this run only saves the downloaded asset as-is.
// Such a run must never treat the asset as a GUI installer or redirect output to
// a GUI target, even when the file name looks like *setup*.exe or *.msi.
func pureDownload(opts Options) bool {
	return opts.DownloadOnly && opts.ExtractFile == "" && !opts.All
}

// runAssetURL downloads, verifies and extracts one selected asset URL. opts is a
// copy for this asset, so verification state never leaks between assets.
func (r *InstallRunner) runAssetURL(finder Finder, tool, url string, assets []string, opts Options, output io.Writer) (RunResult, error) {
	verbosef("selected asset url: %s", url)
	assetID, assetSize, assetUpdatedAt, assetDigest, _ := assetMetadata(finder, url)
	if opts.Verify == "" && !opts.Hash && strings.HasPrefix(assetDigest, "sha256:") {
		opts.Verify = strings.TrimPrefix(assetDigest, "sha256:")
	}
	withAssetMetadata := func(result RunResult) RunResult {
		result.AssetID = assetID
		result.AssetSize = assetSize
		result.AssetUpdatedAt = assetUpdatedAt
		result.AssetDigest = assetDigest
		return result
	}

	if _, err := fmt.Fprintf(output, "📦 Asset %s\n", url); err != nil {
		return RunResult{}, err
	}
	if err := validateInstallAction(opts); err != nil {
		return RunResult{}, err
	}
	if err := validateRenamePatterns(opts.RenameFiles); err != nil {
		return RunResult{}, err
	}

	downloaded, err := r.downloadBody(url, opts)
	if err != nil {
		return RunResult{}, fmt.Errorf("%s (URL: %s)", err, url)
	}
	defer downloaded.Close()

	sumAsset := checksumAsset(url, assets)

	verifier, err := r.Service.SelectVerifier(sumAsset, &opts)
	if err != nil {
		return RunResult{}, err
	}
	verbosef("verifier: checksum_asset=%t verify_arg=%t", sumAsset != "", opts.Verify != "")
	verified, err := downloaded.Open()
	if err != nil {
		return RunResult{}, err
	}
	err = verifier.Verify(verified)
	closeErr := verified.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return RunResult{}, err
	}
	if opts.Verify == "" && sumAsset != "" {
		if _, err := fmt.Fprintf(output, "Checksum verified with %s\n", path.Base(sumAsset)); err != nil {
			return RunResult{}, err
		}
	} else if opts.Verify != "" {
		ccolor.Fprintln(output, "<success>Checksum verified</>")
	}

	if pureDownload(opts) {
		result, err := r.extractDownloadedBody(url, tool, downloaded, opts, output)
		if err != nil {
			return RunResult{}, err
		}
		return withAssetMetadata(result), nil
	}

	if opts.URLTemplate.InstallAction == InstallActionRunAsset {
		source, err := downloaded.Open()
		if err != nil {
			return RunResult{}, err
		}
		assetPath, err := r.materializeRunAsset(source, url, opts)
		closeErr := source.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return RunResult{}, err
		}
		ccolor.Fprintf(output, "Running installer asset: <cyan>%s</>\n", assetPath)
		if err := r.runAsset(assetPath, opts.URLTemplate.InstallArgs); err != nil {
			return RunResult{}, err
		}
		return withAssetMetadata(RunResult{
			URL:         url,
			Tool:        tool,
			Asset:       path.Base(url),
			InstallMode: InstallModeRunAsset,
			Version:     opts.URLTemplate.ResolvedVersion,
		}), nil
	}

	result, err := r.extractDownloadedBody(url, tool, downloaded, opts, output)
	if err != nil {
		return RunResult{}, err
	}
	return withAssetMetadata(result), nil
}

func assetMetadata(finder Finder, url string) (id, size int64, updatedAt time.Time, digest string, ok bool) {
	if finder == nil || url == "" {
		return 0, 0, time.Time{}, "", false
	}
	metaFinder, ok := finder.(assetMetadataFinder)
	if !ok {
		return 0, 0, time.Time{}, "", false
	}
	return metaFinder.AssetMetadata(url)
}

func operationDisplayName(operation string) string {
	switch operation {
	case OperationUpdate:
		return "Update"
	default:
		return "Install"
	}
}

func versionDisplaySuffix(opts Options) string {
	if opts.CurrentVersion != "" && opts.TargetVersion != "" {
		return fmt.Sprintf(" (<info>%s</> -> <info>%s</>)", opts.CurrentVersion, opts.TargetVersion)
	}
	if opts.TargetVersion != "" {
		return fmt.Sprintf(" (<info>%s</>)", opts.TargetVersion)
	}
	return ""
}

func (r *InstallRunner) extractDownloadedBody(url, tool string, downloaded downloadBodyResult, opts Options, output io.Writer) (RunResult, error) {
	assetName := firstNonEmpty(downloaded.Filename, assetFilename(url))
	if pureDownload(opts) {
		// `eget download` only saves the asset; skip GUI installer detection,
		// the launch prompt and installer launch even for installer-looking names.
		opts.IsGUI = false
		opts.InstallMode = ""
	}
	inferGUIInstallMode(&opts, assetName)
	if portableGUIArchiveExtractAll(url, opts) {
		opts.All = true
	}
	// Read the file target before extraction, which creates the --to directory
	// tree for an extract-all run.
	fileTarget := explicitFileTarget(opts)
	extractor, err := SelectExtractorAs[Extractor](r.Service, assetName, tool, &opts)
	if err != nil {
		return RunResult{}, err
	}
	verbosef("extractor selected for tool=%s", tool)
	source, err := downloaded.Open()
	if err != nil {
		return RunResult{}, err
	}
	defer source.Close()

	if opts.All {
		_, goArchive := extractor.(*ArchiveExtractor)
		_, systemArchive := extractor.(*System7zExtractor)
		direct, ok := extractor.(DirectAllExtractor)
		withOptions, supportsOptions := extractor.(directAllExtractorWithOptions)
		if ok && effectiveOutput(opts) != "-" && (len(opts.RenameFiles) == 0 || (opts.StripComponents > 0 && supportsOptions && (goArchive || systemArchive))) {
			result := RunResult{
				URL:         url,
				Tool:        tool,
				Asset:       assetName,
				IsGUI:       opts.IsGUI,
				InstallMode: opts.InstallMode,
			}
			var paths []string
			if len(opts.RenameFiles) > 0 {
				paths, err = withOptions.ExtractAllToWithOptions(source, downloaded.Size, effectiveOutput(opts), ArchiveExtractOptions{
					StripComponents: opts.StripComponents,
					ArchiveName:     assetName,
					RenameFiles:     opts.RenameFiles,
				})
			} else {
				paths, err = extractAllTo(direct, source, downloaded.Size, effectiveOutput(opts), opts.StripComponents, assetName)
			}
			if err != nil {
				return RunResult{}, err
			}
			if fileTarget != "" {
				paths, err = collectSingleFileOutput(fileTarget, paths)
				if err != nil {
					return RunResult{}, err
				}
			}
			if opts.IsGUI && opts.InstallMode == InstallModePortable && !opts.OutputExplicit {
				paths = hoistPortableAppBundle(effectiveOutput(opts), opts.GuiTarget, paths)
			}
			printExtractedPaths(output, paths)
			for _, out := range paths {
				verbosef("extract output: %s", out)
				if out != "-" {
					result.ExtractedFiles = append(result.ExtractedFiles, out)
				}
			}
			return result, nil
		}
	}

	bin, bins, err := extractor.Extract(source, downloaded.Size, opts.All)
	if len(bins) != 0 && err != nil && !opts.All {
		if selected, ok := autoExtractCurrentPlatformExecutables(bins, opts); ok {
			bins = selected
			opts.All = true
			err = nil
		} else {
			bin, opts.All, err = r.resolveExtractedFile(bins, opts)
			if err != nil {
				return RunResult{}, err
			}
		}
	} else if err != nil && len(bins) == 0 {
		return RunResult{}, err
	}
	if len(bins) == 0 {
		bins = []ExtractedFile{bin}
	}
	selectedName := selectedFileName(assetName, bin)
	knownGUI := opts.IsGUI
	knownInstallMode := opts.InstallMode
	if opts.IsGUI && opts.InstallMode == "" {
		opts.InstallMode = DetectGUIInstallMode(true, selectedName)
	} else if !opts.All && !pureDownload(opts) && DetectInstallerKind(selectedName) != InstallerKindUnknown {
		opts.IsGUI = true
		opts.InstallMode = InstallModeInstaller
		// Ask only when the installer behaviour is new for this package. A package
		// already recorded/configured as a GUI installer is launched directly, even
		// when the asset name carries "setup"/"installer" (eget update of
		// DBX_0.6.58_x64-setup.exe used to ask while navop-...-windows-x64.exe did not).
		if !opts.DeferInstaller && !(knownGUI && knownInstallMode == InstallModeInstaller) {
			confirmed, err := r.confirmLaunchInstaller(selectedName)
			if err != nil {
				return RunResult{}, err
			}
			if !confirmed {
				return RunResult{}, fmt.Errorf("installer launch cancelled")
			}
		}
	}

	result := RunResult{
		URL:         url,
		Tool:        tool,
		Asset:       assetName,
		IsGUI:       opts.IsGUI,
		InstallMode: opts.InstallMode,
		Version:     opts.URLTemplate.ResolvedVersion,
	}
	if opts.InstallMode == InstallModeInstaller {
		directAsset := path.Base(bin.ArchiveName) == path.Base(assetName)
		installerPath, err := r.materializeInstallerFile(source, url, bin, opts, directAsset)
		if err != nil {
			return RunResult{}, err
		}
		if opts.DeferInstaller {
			// The caller runs the installer itself; the file is in place.
			result.InstallerFile = installerPath
			return result, nil
		}
		result, err := r.launchGUIInstaller(installerPath, bin, opts)
		if err != nil {
			return RunResult{}, err
		}
		result.URL = url
		result.Tool = tool
		// Keep the published asset name: the previous selection on the next run is
		// matched against the release asset list, and a cache/archive file name
		// would never match.
		result.Asset = assetName
		return result, nil
	}

	// extract-all writes into a directory tree, so a file target only fits the
	// single-file result; collectSingleFileOutput reports the other case.
	pathAll := opts.All && fileTarget == ""
	extract := func(file ExtractedFile, multiple bool) (string, error) {
		out, err := outputPath(file, effectiveOutput(opts), pathAll, opts.Name, opts.OutputExplicit, opts.RenameFiles)
		if err != nil {
			return "", err
		}
		if err := file.Extract(out); err != nil {
			return "", err
		}
		verbosef("extract output: %s", out)
		printExtractedFile(output, file.ArchiveName, out, multiple)
		if out != "-" && shouldApplyDownloadedModTime(file, url, opts, downloaded.ModTime) {
			if err := applyModTime(out, downloaded.ModTime); err != nil {
				return "", err
			}
		}
		return out, nil
	}

	if opts.All {
		multiple := len(bins) > 1
		if multiple && fileTarget != "" {
			return RunResult{}, fileTargetMultipleFilesError(fileTarget, len(bins))
		}
		if multiple {
			ccolor.Fprintln(output, "✅ Extracted files:")
		}
		for _, file := range bins {
			out, err := extract(file, multiple)
			if err != nil {
				return RunResult{}, err
			}
			if out != "-" {
				result.ExtractedFiles = append(result.ExtractedFiles, out)
			}
		}
	} else {
		out, err := extract(bin, false)
		if err != nil {
			return RunResult{}, err
		}
		if out != "-" {
			result.ExtractedFiles = append(result.ExtractedFiles, out)
		}
	}

	return result, nil
}

func printExtractedPaths(output io.Writer, paths []string) {
	if len(paths) > 1 {
		ccolor.Fprintln(output, "✅ Extracted files:")
		for _, out := range paths {
			ccolor.Fprintf(output, " - <cyan>%s</>\n", out)
		}
		return
	}
	for _, out := range paths {
		ccolor.Fprintf(output, "✅ Extracted <cyan>%s</>\n", out)
	}
}

func printExtractedFile(output io.Writer, archiveName, out string, multiple bool) {
	if multiple {
		ccolor.Fprintf(output, " - <info>%s</> to <cyan>%s</>\n", archiveName, out)
		return
	}
	ccolor.Fprintf(output, "✅ Extracted <info>%s</> to <cyan>%s</>\n", archiveName, out)
}

func (r *InstallRunner) loadInstalled() (map[string]string, map[string]string, error) {
	if r.InstalledLoad == nil {
		return map[string]string{}, map[string]string{}, nil
	}
	return r.InstalledLoad()
}

func checksumAsset(asset string, assets []string) string {
	for _, candidate := range assets {
		if candidate == asset+".sha256sum" || candidate == asset+".sha256" {
			return candidate
		}
	}
	return ""
}
