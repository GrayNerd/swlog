package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// appDataBaseDir is the per-user configuration directory for SWLog. Inside it
// production and development builds keep completely separate data folders
// ("prod" and "dev"), so trying a development build never touches the real
// logbook.
func appDataBaseDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return "", fmt.Errorf("could not resolve user config directory: %w", err)
	}
	return filepath.Join(dir, "swlog", appDataScopeName()), nil
}

// appDataPath returns the full path of filename inside the active (prod or
// dev) SWLog data folder.
func appDataPath(filename string) (string, error) {
	dir, err := appDataBaseDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, filename), nil
}
