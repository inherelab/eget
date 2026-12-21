//go:build windows

package install

import (
	"strings"
	"testing"
)

func TestLaunchWindowsInstallerUsesRunAsShellExecute(t *testing.T) {
	orig := shellExecute
	defer func() { shellExecute = orig }()

	var gotVerb, gotFile, gotArgs string
	shellExecute = func(verb, file, args string) error {
		gotVerb = verb
		gotFile = file
		gotArgs = args
		return nil
	}

	if err := launchWindowsInstaller("C:/Temp/setup.exe", InstallerKindEXE, InstallerLaunchOptions{}); err != nil {
		t.Fatalf("launch exe installer: %v", err)
	}
	if gotVerb != "runas" || gotFile != "C:/Temp/setup.exe" || gotArgs != "" {
		t.Fatalf("unexpected shell execute call verb=%q file=%q args=%q", gotVerb, gotFile, gotArgs)
	}

	if err := launchWindowsInstaller("C:/Temp/app.msi", InstallerKindMSI, InstallerLaunchOptions{}); err != nil {
		t.Fatalf("launch msi installer: %v", err)
	}
	if gotVerb != "runas" || gotFile != "msiexec.exe" || gotArgs != `/i "C:/Temp/app.msi"` {
		t.Fatalf("unexpected shell execute call verb=%q file=%q args=%q", gotVerb, gotFile, gotArgs)
	}

	if err := launchWindowsInstaller("C:/Temp/app.msi", InstallerKindMSI, InstallerLaunchOptions{Silent: true}); err != nil {
		t.Fatalf("launch silent msi installer: %v", err)
	}
	if gotFile != "msiexec.exe" || !strings.Contains(gotArgs, "/qn") {
		t.Fatalf("expected unattended install, got verb=%q file=%q args=%q", gotVerb, gotFile, gotArgs)
	}

	if err := launchWindowsInstaller("C:/Temp/niubash-setup.exe", InstallerKindEXE, InstallerLaunchOptions{
		Args: []string{"/VERYSILENT", "/NORESTART"},
	}); err != nil {
		t.Fatalf("launch exe installer with args: %v", err)
	}
	if gotFile != "C:/Temp/niubash-setup.exe" || gotArgs != "/VERYSILENT /NORESTART" {
		t.Fatalf("unexpected exe shell execute call file=%q args=%q", gotFile, gotArgs)
	}
}
