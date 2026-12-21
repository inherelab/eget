package install

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/inherelab/eget/internal/filekind"
)

type InstallerKind string

const (
	InstallerKindUnknown InstallerKind = ""
	InstallerKindMSI     InstallerKind = "msi"
	InstallerKindEXE     InstallerKind = "exe"
)

// InstallerLaunchOptions controls how a downloaded GUI installer is launched.
type InstallerLaunchOptions struct {
	// Silent asks for an unattended install where the installer kind has an
	// unambiguous convention (MSI /qn /norestart).
	Silent bool
	// Args are additional arguments passed to the installer. For MSI they are
	// appended after eget's msiexec arguments; for EXE they are passed to the
	// installer directly.
	Args []string
}

// InstallerLauncher starts a downloaded GUI installer.
type InstallerLauncher interface {
	LaunchInstaller(path string, kind InstallerKind, opts InstallerLaunchOptions) error
}

type DefaultInstallerLauncher struct {
	GOOS string
}

func DetectGUIInstallMode(isGUI bool, fileName string) string {
	if !isGUI {
		return ""
	}
	lower := strings.ToLower(filepath.Base(fileName))
	if strings.Contains(lower, "portable") {
		return InstallModePortable
	}
	switch filepath.Ext(lower) {
	case filekind.ExtExe, filekind.ExtMsi:
		return InstallModeInstaller
	}
	return InstallModePortable
}

// inferGUIInstallMode fills an empty install mode for a GUI target before
// extraction. This keeps archive-based GUI apps (such as macOS *.app bundles
// packaged as zip/tar.gz) on the portable extract-all path instead of treating
// the archive as a single binary, while direct .exe/.msi assets still default
// to installer mode.
func inferGUIInstallMode(opts *Options, filename string) {
	if opts == nil || !opts.IsGUI || opts.InstallMode != "" || opts.All || opts.ExtractFile != "" {
		return
	}
	opts.InstallMode = DetectGUIInstallMode(true, filename)
}

func DetectInstallerKind(fileName string) InstallerKind {
	lower := strings.ToLower(filepath.Base(fileName))
	switch {
	case strings.HasSuffix(lower, filekind.ExtMsi):
		return InstallerKindMSI
	case strings.HasSuffix(lower, filekind.ExtExe) && (strings.Contains(lower, "setup") || strings.Contains(lower, "installer")):
		return InstallerKindEXE
	default:
		return InstallerKindUnknown
	}
}

func (l DefaultInstallerLauncher) LaunchInstaller(path string, kind InstallerKind, opts InstallerLaunchOptions) error {
	goos := l.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	if goos != "windows" {
		return fmt.Errorf("launching GUI installer %s is unsupported on %s", filepath.Base(path), goos)
	}
	return launchWindowsInstaller(path, kind, opts)
}

// windowsInstallerCommand renders the launcher target and arguments. Silent
// flags are only added for MSI, where `/qn` is a firm convention; EXE
// installers (NSIS, Inno Setup, custom bootstrappers) disagree on their flags,
// so callers pass those through install_args.
func windowsInstallerCommand(path string, kind InstallerKind, opts InstallerLaunchOptions) (string, string, error) {
	switch kind {
	case InstallerKindMSI:
		args := "/i " + quoteWindowsArg(path)
		if opts.Silent {
			args += " /qn /norestart"
		}
		if extra := joinWindowsArgs(opts.Args); extra != "" {
			args += " " + extra
		}
		return "msiexec.exe", args, nil
	case InstallerKindEXE:
		return path, joinWindowsArgs(opts.Args), nil
	default:
		return "", "", fmt.Errorf("unsupported installer kind for %s", filepath.Base(path))
	}
}

func joinWindowsArgs(args []string) string {
	var b []byte
	for _, arg := range args {
		if len(b) > 0 {
			b = append(b, ' ')
		}
		b = appendEscapeWindowsArg(b, arg, false)
	}
	return string(b)
}

func quoteWindowsArg(arg string) string {
	return string(appendEscapeWindowsArg(nil, arg, true))
}

// appendEscapeWindowsArg escapes one argument following the Windows
// CommandLineToArgvW rules. It mirrors syscall.EscapeArg, which is only
// available in Windows builds, so GUI command rendering stays testable on every
// platform. forceQuote wraps the argument even when it has no whitespace.
func appendEscapeWindowsArg(b []byte, arg string, forceQuote bool) []byte {
	if len(arg) == 0 {
		return append(b, `""`...)
	}
	needsBackslash := false
	hasSpace := forceQuote
	for i := 0; i < len(arg); i++ {
		switch arg[i] {
		case '"', '\\':
			needsBackslash = true
		case ' ', '\t':
			hasSpace = true
		}
	}
	if !needsBackslash && !hasSpace {
		return append(b, arg...)
	}
	if !needsBackslash {
		b = append(b, '"')
		b = append(b, arg...)
		return append(b, '"')
	}
	if hasSpace {
		b = append(b, '"')
	}
	slashes := 0
	for i := 0; i < len(arg); i++ {
		c := arg[i]
		switch c {
		default:
			slashes = 0
		case '\\':
			slashes++
		case '"':
			for ; slashes > 0; slashes-- {
				b = append(b, '\\')
			}
			b = append(b, '\\')
		}
		b = append(b, c)
	}
	if hasSpace {
		for ; slashes > 0; slashes-- {
			b = append(b, '\\')
		}
		b = append(b, '"')
	}
	return b
}
