package install

import (
	"runtime"
	"strings"
	"testing"
)

func TestDetectGUIInstallMode(t *testing.T) {
	tests := []struct {
		name  string
		isGUI bool
		file  string
		want  string
	}{
		{"non gui msi stays empty", false, "app.msi", ""},
		{"gui msi installer", true, "app.msi", InstallModeInstaller},
		{"gui setup exe installer", true, "PicoClaw-Setup.exe", InstallModeInstaller},
		{"gui installer exe installer", true, "foo-installer-x64.exe", InstallModeInstaller},
		{"gui plain exe installer", true, "picoclaw.exe", InstallModeInstaller},
		{"gui portable exe portable", true, "picoclaw-portable.exe", InstallModePortable},
		{"gui portable zip portable", true, "picoclaw-portable.zip", InstallModePortable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DetectGUIInstallMode(tt.isGUI, tt.file)
			if got != tt.want {
				t.Fatalf("DetectGUIInstallMode(%t, %q) = %q, want %q", tt.isGUI, tt.file, got, tt.want)
			}
		})
	}
}

func TestWindowsInstallerCommand(t *testing.T) {
	file, args, err := windowsInstallerCommand("C:/Temp/app.msi", InstallerKindMSI, InstallerLaunchOptions{})
	if err != nil {
		t.Fatalf("msi command: %v", err)
	}
	if file != "msiexec.exe" || args != `/i "C:/Temp/app.msi"` {
		t.Fatalf("unexpected msi command: file=%s args=%s", file, args)
	}
	file, args, err = windowsInstallerCommand("C:/Temp/setup.exe", InstallerKindEXE, InstallerLaunchOptions{})
	if err != nil {
		t.Fatalf("exe command: %v", err)
	}
	if file != "C:/Temp/setup.exe" || args != "" {
		t.Fatalf("unexpected exe command: file=%s args=%s", file, args)
	}
}

func TestWindowsInstallerCommandSilentFlags(t *testing.T) {
	_, silentArgs, err := windowsInstallerCommand(`C:\tmp\app.msi`, InstallerKindMSI, InstallerLaunchOptions{Silent: true})
	if err != nil {
		t.Fatalf("silent msi command: %v", err)
	}
	if !strings.Contains(silentArgs, "/qn") || !strings.Contains(silentArgs, "/norestart") {
		t.Fatalf("expected unattended msi flags, got %q", silentArgs)
	}

	_, plainArgs, err := windowsInstallerCommand(`C:\tmp\app.msi`, InstallerKindMSI, InstallerLaunchOptions{})
	if err != nil {
		t.Fatalf("interactive msi command: %v", err)
	}
	if strings.Contains(plainArgs, "/qn") {
		t.Fatalf("interactive msi command must not be silent: %q", plainArgs)
	}

	// EXE installers disagree on flags, so silent leaves them untouched.
	file, exeArgs, err := windowsInstallerCommand(`C:\tmp\app-setup.exe`, InstallerKindEXE, InstallerLaunchOptions{Silent: true})
	if err != nil {
		t.Fatalf("exe command: %v", err)
	}
	if file != `C:\tmp\app-setup.exe` || exeArgs != "" {
		t.Fatalf("unexpected exe command: %q %q", file, exeArgs)
	}
}

func TestWindowsInstallerCommandInstallArgs(t *testing.T) {
	file, args, err := windowsInstallerCommand("C:/Temp/niubash-setup.exe", InstallerKindEXE, InstallerLaunchOptions{
		Args: []string{"/VERYSILENT", "/NORESTART", "/CURRENTUSER", "/SUPPRESSMSGBOXES"},
	})
	if err != nil {
		t.Fatalf("exe command: %v", err)
	}
	if file != "C:/Temp/niubash-setup.exe" {
		t.Fatalf("unexpected exe file: %q", file)
	}
	if args != `/VERYSILENT /NORESTART /CURRENTUSER /SUPPRESSMSGBOXES` {
		t.Fatalf("unexpected exe install args: %q", args)
	}

	_, args, err = windowsInstallerCommand("C:/Temp/niubash-setup.exe", InstallerKindEXE, InstallerLaunchOptions{
		Args: []string{"/DIR=C:\\Program Files\\Niubash", "", "say \"hi\""},
	})
	if err != nil {
		t.Fatalf("exe quoted args: %v", err)
	}
	if args != `"/DIR=C:\Program Files\Niubash" "" "say \"hi\""` {
		t.Fatalf("unexpected quoted exe args: %q", args)
	}

	file, args, err = windowsInstallerCommand(`C:\Program Files\My App\app.msi`, InstallerKindMSI, InstallerLaunchOptions{
		Silent: true,
		Args:   []string{"ALLUSERS=1", "TARGETDIR=C:\\Program Files\\Target"},
	})
	if err != nil {
		t.Fatalf("msi command: %v", err)
	}
	if file != "msiexec.exe" {
		t.Fatalf("unexpected msi file: %q", file)
	}
	want := `/i "C:\Program Files\My App\app.msi" /qn /norestart ALLUSERS=1 "TARGETDIR=C:\Program Files\Target"`
	if args != want {
		t.Fatalf("unexpected msi args: got %q want %q", args, want)
	}
}

func TestDefaultInstallerLauncherRejectsUnsupportedPlatform(t *testing.T) {
	goos := runtime.GOOS
	if goos == "windows" {
		goos = "linux"
	}
	launcher := DefaultInstallerLauncher{GOOS: goos}
	if err := launcher.LaunchInstaller("/tmp/app.msi", InstallerKindMSI, InstallerLaunchOptions{}); err == nil {
		t.Fatal("expected non-windows msi launcher to fail")
	}
}
