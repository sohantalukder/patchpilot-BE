package fingerprint

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// skipDirs are generated or per-user directories that never count as native source.
var skipDirs = []string{"build", ".gradle", ".cxx", "Pods", "DerivedData", "xcuserdata", ".idea", "node_modules"}

// treeFiles lists regular files under root (relative to dir, slash-separated),
// skipping generated directories and symlinks, so the result is stable.
func treeFiles(dir, root string, skip func(rel string) bool) ([]string, error) {
	var out []string
	base := filepath.Join(dir, root)
	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != base && slices.Contains(skipDirs, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || d.Name() == ".DS_Store" {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if skip == nil || !skip(rel) {
			out = append(out, rel)
		}
		return nil
	})
	slices.Sort(out)
	return out, err
}

// digestFiles hashes each file as path NUL bytes NUL, in the given (sorted) order.
func digestFiles(dir string, rels []string) (string, error) {
	h := sha256.New()
	for _, rel := range rels {
		f, err := os.Open(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		_, _ = io.WriteString(h, rel+"\x00")
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return "", err
		}
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// existing keeps the paths (relative to dir) that are regular files.
func existing(dir string, rels ...string) []string {
	var out []string
	for _, rel := range rels {
		if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err == nil && info.Mode().IsRegular() {
			out = append(out, rel)
		}
	}
	slices.Sort(out)
	return out
}

// isGradleLockfile matches Gradle dependency lockfiles (gradle.lockfile, buildscript-gradle.lockfile, ...).
func isGradleLockfile(rel string) bool { return strings.HasSuffix(rel, ".lockfile") }
