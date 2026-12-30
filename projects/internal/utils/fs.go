package utils

import (
	"io/fs"
	"os"
	"path/filepath"

	"github.com/sirupsen/logrus"
)

// WriteFileIfChanged replaces path with data only when its content differs,
// through a rename, so a reader never sees it half written. The resident
// process reads the file only when it starts; permission rules that changed
// reach it as a control request instead (agentboot/engine applyLive), and
// never restart it.
func WriteFileIfChanged(path string, data []byte, perm os.FileMode) error {
	if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), perm)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// MakeWritable adds the owner's write bit to everything under dir, so a
// RemoveAll can take read-only caches (0555 directories, 0444 files) down.
// A missing dir is fine; anything else is logged by the caller's remove.
func MakeWritable(dir string) {
	if err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.Mode().Perm()&0o200 == 0 {
			_ = os.Chmod(p, info.Mode().Perm()|0o200)
		}
		return nil
	}); err != nil {
		logrus.WithError(err).WithField("dir", dir).Warn("projects: cannot make the temp dir writable")
	}
}

// DirExists reports whether p is an existing directory.
func DirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
