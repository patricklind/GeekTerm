//go:build !windows

package transfer

import (
	"errors"
	"os"
	"path/filepath"
)

func puttySessions() ([]*saved, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		config = filepath.Join(home, ".config")
	}
	for _, dir := range []string{os.Getenv("PUTTYDIR"), filepath.Join(config, "putty"), filepath.Join(home, ".putty")} {
		if !filepath.IsAbs(dir) {
			continue
		}
		list, err := puttyFolder(filepath.Join(dir, "sessions"))
		if errors.Is(err, os.ErrNotExist) || err == nil && len(list) == 0 {
			continue
		}
		return sorted(list), err
	}
	return nil, errNoPuTTY
}
