// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// CopyOpts holds the options of CopyDir.
type CopyOpts struct {
	// Ignore lists what is left out. A pattern without a slash matches a
	// name at any depth. A pattern that starts with a slash matches a path
	// from the root of src, with everything under it.
	Ignore []string
}

// CopyDir copies the folders and regular files of src into dst and returns
// the number of files copied. It follows no link and overwrites nothing.
func CopyDir(src, dst string, opts CopyOpts) (int, error) {
	n := 0
	err := filepath.WalkDir(src, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, name)
		if err != nil {
			return err
		}
		if rel == "." {
			if err := os.Mkdir(dst, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
			return nil
		}
		if ignored(filepath.ToSlash(rel), opts.Ignore) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.Mkdir(target, 0o755)
		case d.Type().IsRegular():
			if err := copyFile(name, target); err != nil {
				return err
			}
			n++
			return nil
		}
		slog.Debug("copy: left out", "path", name, "type", d.Type().String())
		return nil
	})
	return n, err
}

// ignored reports whether the slash path rel matches one of the patterns.
func ignored(rel string, patterns []string) bool {
	for _, p := range patterns {
		if root, ok := strings.CutPrefix(p, "/"); ok {
			if rel == root {
				return true
			}
			continue
		}
		if path.Base(rel) == p {
			return true
		}
	}
	return false
}

// copyFile copies the regular file src to the new file dst with the
// permission bits of src.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	perm := info.Mode().Perm()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Chmod(perm); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
