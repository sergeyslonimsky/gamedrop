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

// dirSize reports a directory's size in whichever unit keeps it readable, in
// parentheses, or "" when it is empty or unreadable. A shader cache measured in
// gigabytes reads as "0.0 GB", which tells the user nothing about what they are
// agreeing to delete.
func dirSize(dir string) string {
	var total int64
	err := filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	if err != nil || total == 0 {
		return ""
	}

	switch {
	case total >= 1<<30:
		return fmt.Sprintf("(%.1f GB)", float64(total)/(1<<30))
	case total >= 1<<20:
		return fmt.Sprintf("(%.0f MB)", float64(total)/(1<<20))
	default:
		return fmt.Sprintf("(%.0f KB)", float64(total)/(1<<10))
	}
}
