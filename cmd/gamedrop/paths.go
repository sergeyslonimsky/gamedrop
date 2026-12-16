package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// resolveExe turns the argument into an absolute path with symlinks resolved.
//
// On Fedora Atomic ~ expands to /home/<user>, which is a symlink to
// /var/home/<user>. Without resolving it, wine sees the installer as
// Z:\home\... and the target directory as Z:\var\home\... — the same drive
// spelled two different ways.
func resolveExe(arg string) (string, error) {
	abs, err := filepath.Abs(arg)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(abs); err != nil {
		return "", fmt.Errorf("cannot find %s: %w", abs, err)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	return abs, nil
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
