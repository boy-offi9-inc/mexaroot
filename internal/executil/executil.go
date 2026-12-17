// Package executil locates executables without the Go runtime's
// exec.LookPath.
//
// LookPath reaches the filesystem through unix.Eaccess, which on arm64 uses
// faccessat2 (syscall 439). Android's seccomp filter — and therefore Termux's
// — does not allow faccessat2, so the call dies with SIGSYS: bad system call
// and takes the whole process down. A PATH walk built on os.Stat avoids the
// syscall entirely: statx/fstatat are allowed and this is the only thing the
// daemon ever needed from LookPath.
package executil

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrNotFound is returned when no executable matches the name on the PATH.
var ErrNotFound = errors.New("executable not found in PATH")

// Find returns the absolute path of name if it is an executable file on the
// current PATH. A name that already contains a path separator is checked
// directly, matching exec.LookPath's behaviour.
func Find(name string) (string, error) {
	if name == "" {
		return "", ErrNotFound
	}
	if strings.ContainsRune(name, os.PathSeparator) {
		if isExecutable(name) {
			return filepath.Abs(name)
		}
		return "", ErrNotFound
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, name)
		if isExecutable(candidate) {
			return candidate, nil
		}
	}
	return "", ErrNotFound
}

// FindAll returns every executable match on the PATH, in PATH order. It exists
// so callers can report alternatives instead of silently picking the first.
func FindAll(name string) []string {
	var found []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, name)
		if isExecutable(candidate) {
			found = append(found, candidate)
		}
	}
	return found
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		// Windows has no exec permission bits; os/exec.LookPath checks only
		// existence there, so Find must too — otherwise every helper lookup
		// fails and Windows CI breaks.
		return true
	}
	return info.Mode().Perm()&0o111 != 0
}
