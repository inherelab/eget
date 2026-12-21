package app

import (
	"path/filepath"
	"testing"

	"github.com/gookit/goutil/x/assert"
	cfgpkg "github.com/inherelab/eget/internal/config"
	"github.com/inherelab/eget/internal/install"
	storepkg "github.com/inherelab/eget/internal/installed"
)

func TestExtractOptionsMapOmitsGuiTargetForCLIInstall(t *testing.T) {
	got := extractOptionsMap(install.Options{
		Output:    "C:/Users/inhere/.local/bin",
		GuiTarget: "D:/Program/Tools",
	}, false)

	if _, ok := got["gui_target"]; ok {
		t.Fatalf("expected non-GUI install options to omit gui_target, got %#v", got)
	}
	assert.Eq(t, "C:/Users/inhere/.local/bin", got["output"])
	assert.Eq(t, false, got["output_explicit"])
}

func TestExtractOptionsMapRecordsExplicitOutput(t *testing.T) {
	got := extractOptionsMap(install.Options{
		Output:         "D:/Apps/PicoClaw",
		OutputExplicit: true,
		GuiTarget:      "D:/Program/Tools",
		IsGUI:          true,
		InstallMode:    install.InstallModePortable,
	}, true)

	assert.Eq(t, "D:/Apps/PicoClaw", got["output"])
	assert.Eq(t, true, got["output_explicit"])
}

func TestOptionsFromInstalledEntryRestoresPortableGUIOutputSemantics(t *testing.T) {
	t.Run("recorded default output stays implicit", func(t *testing.T) {
		entry := storepkg.Entry{
			IsGUI:          true,
			InstallMode:    install.InstallModePortable,
			ExtractedFiles: []string{"/Applications/Kero.app/Contents/Info.plist"},
			Options: map[string]any{
				"output":          "/usr/local/bin",
				"output_explicit": false,
				"gui_target":      "/Applications",
				"is_gui":          true,
			},
		}

		opts := optionsFromInstalledEntry(entry)

		assert.Eq(t, "", opts.Output)
		assert.False(t, opts.OutputExplicit)
		assert.True(t, opts.IsGUI)
		assert.Eq(t, install.InstallModePortable, opts.InstallMode)
	})

	t.Run("legacy entry under gui target keeps gui target", func(t *testing.T) {
		entry := storepkg.Entry{
			IsGUI:          true,
			InstallMode:    install.InstallModePortable,
			ExtractedFiles: []string{"/Applications/Kero.app/Contents/Info.plist"},
			Options: map[string]any{
				"output":     "/usr/local/bin",
				"gui_target": "/Applications",
				"is_gui":     true,
			},
		}

		opts := optionsFromInstalledEntry(entry)

		assert.Eq(t, "", opts.Output)
		assert.False(t, opts.OutputExplicit)
	})

	t.Run("legacy entry without install mode keeps gui target", func(t *testing.T) {
		entry := storepkg.Entry{
			IsGUI:          true,
			ExtractedFiles: []string{"/Applications/Kero.app/Contents/Info.plist"},
			Options: map[string]any{
				"output":     "/usr/local/bin",
				"gui_target": "/Applications",
				"is_gui":     true,
			},
		}

		opts := optionsFromInstalledEntry(entry)

		assert.Eq(t, "", opts.Output)
		assert.False(t, opts.OutputExplicit)
		assert.True(t, opts.IsGUI)
	})

	t.Run("explicit output stays explicit", func(t *testing.T) {
		entry := storepkg.Entry{
			IsGUI:          true,
			InstallMode:    install.InstallModePortable,
			ExtractedFiles: []string{"/custom/Kero.app/Contents/Info.plist"},
			Options: map[string]any{
				"output":          "/custom",
				"output_explicit": true,
				"gui_target":      "/Applications",
			},
		}

		opts := optionsFromInstalledEntry(entry)

		assert.Eq(t, "/custom", opts.Output)
		assert.True(t, opts.OutputExplicit)
		assert.True(t, opts.IsGUI)
		assert.Eq(t, install.InstallModePortable, opts.InstallMode)
	})
}

func TestExtractOptionsMapKeepsGuiTargetForGUIInstall(t *testing.T) {
	got := extractOptionsMap(install.Options{
		Output:      "C:/Users/inhere/.local/bin",
		GuiTarget:   "D:/Program/Tools",
		InstallMode: install.InstallModeInstaller,
	}, true)

	assert.Eq(t, "D:/Program/Tools", got["gui_target"])
	assert.Eq(t, true, got["is_gui"])
	assert.Eq(t, install.InstallModeInstaller, got["install_mode"])
}

func TestExtractOptionsMapKeepsStripComponents(t *testing.T) {
	got := extractOptionsMap(install.Options{StripComponents: 1}, false)

	assert.Eq(t, 1, got["strip_components"])
}

func TestResolveInstallOptionsPassesGlobalSys7zPath(t *testing.T) {
	cfg := cfgpkg.NewFile()
	path := "~/bin/7z"
	cfg.Global.Sys7zPath = &path

	svc := Service{
		LoadConfig: func() (*cfgpkg.File, error) {
			return cfg, nil
		},
	}

	opts, err := svc.resolveInstallOptions("owner/repo", install.Options{}, false)
	if err != nil {
		t.Fatalf("resolve install options: %v", err)
	}

	assert.Contains(t, filepath.ToSlash(opts.Sys7zPath), "bin/7z")
}

func TestResolveInstallOptionsKeepsCallerOnlyInstallerFlags(t *testing.T) {
	cfg := cfgpkg.NewFile()
	svc := Service{
		LoadConfig: func() (*cfgpkg.File, error) {
			return cfg, nil
		},
	}

	// Silent and DeferInstaller are the caller's decision, not the config's: they
	// must survive the merge or the console (and --silent) silently lose them.
	opts, err := svc.resolveInstallOptions("owner/repo", install.Options{Silent: true, DeferInstaller: true}, false)
	if err != nil {
		t.Fatalf("resolve install options: %v", err)
	}

	assert.Eq(t, true, opts.Silent)
	assert.Eq(t, true, opts.DeferInstaller)
}

func TestResolveInstallOptionsUsesGlobalUserAgent(t *testing.T) {
	cfg := cfgpkg.NewFile()
	userAgent := "custom-agent/1.0"
	cfg.Global.UserAgent = &userAgent

	svc := Service{
		LoadConfig: func() (*cfgpkg.File, error) {
			return cfg, nil
		},
	}

	opts, err := svc.resolveInstallOptions("owner/repo", install.Options{}, false)
	if err != nil {
		t.Fatalf("resolve install options: %v", err)
	}

	assert.Eq(t, "custom-agent/1.0", opts.UserAgent)
}

func TestResolveInstallOptionsKeepsDisableExternalToken(t *testing.T) {
	on, off := true, false
	cases := []struct {
		name   string
		config *bool
		cli    install.Options
		want   bool
	}{
		{name: "config true", config: &on, want: true},
		{name: "config false", config: &off, want: false},
		{name: "config unset", want: false},
		{name: "caller true", cli: install.Options{DisableExternalToken: true}, want: true},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			cfg := cfgpkg.NewFile()
			cfg.Global.DisableExternalToken = tt.config
			svc := Service{
				LoadConfig: func() (*cfgpkg.File, error) {
					return cfg, nil
				},
			}

			opts, err := svc.resolveInstallOptions("owner/repo", tt.cli, false)

			assert.NoErr(t, err)
			assert.Eq(t, tt.want, opts.DisableExternalToken)
		})
	}
}
