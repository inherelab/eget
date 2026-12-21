package configutil

import (
	"fmt"
	"os"
	"path/filepath"

	gconfig "github.com/gookit/config/v2"
	gtoml "github.com/gookit/config/v2/toml"
)

const FormatTOML = "toml"

func NewTOMLManager(name string) *gconfig.Config {
	cfg := gconfig.NewEmpty(name, gconfig.ParseEnv)
	cfg.AddDriver(gtoml.Driver)
	return cfg
}

func LoadTOMLFile(name, path string) (*gconfig.Config, error) {
	cfg := NewTOMLManager(name)
	if err := cfg.LoadFilesByFormat(FormatTOML, path); err != nil {
		return nil, err
	}
	return cfg, nil
}

// LoadTOMLString parses TOML held in memory, for callers that already have the
// document text (the merge writer reads the file itself).
func LoadTOMLString(name, text string) (*gconfig.Config, error) {
	cfg := NewTOMLManager(name)
	if err := cfg.LoadStrings(FormatTOML, text); err != nil {
		return nil, err
	}
	return cfg, nil
}

func SaveTOMLFile(path string, cfg *gconfig.Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return cfg.DumpToFile(path, FormatTOML)
}

// ParseTOMLValue parses a single TOML value expression, such as an inline
// array. Env expansion is intentionally disabled so the literal is stored as
// written by the user.
func ParseTOMLValue(value string) (any, error) {
	cfg := gconfig.NewEmpty("eget-value")
	cfg.AddDriver(gtoml.Driver)
	if err := cfg.LoadStrings(FormatTOML, "value = "+value+"\n"); err != nil {
		return nil, err
	}
	parsed, ok := cfg.GetValue("value", false)
	if !ok {
		return nil, fmt.Errorf("missing parsed value")
	}
	return parsed, nil
}
