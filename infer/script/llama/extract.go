package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Only install native dependencies, Metal resources and licenses. Discard
// archive directory prefixes and never materialize archive symlinks.
func runtimeFile(name string) bool {
	n := strings.ToLower(name)
	return strings.HasSuffix(n, ".dll") || strings.HasSuffix(n, ".so") || strings.Contains(n, ".so.") ||
		strings.HasSuffix(n, ".dylib") || strings.HasSuffix(n, ".metal") || strings.HasSuffix(n, ".metallib") || strings.HasPrefix(n, "license")
}

func writeFile(dir, name string, r io.Reader) error {
	if !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\:") {
		return fmt.Errorf("invalid filename %q", name)
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func extract(archive, dir string) error {
	if strings.HasSuffix(archive, ".zip") {
		z, err := zip.OpenReader(archive)
		if err != nil {
			return err
		}
		defer z.Close()
		for _, entry := range z.File {
			name := path.Base(strings.ReplaceAll(entry.Name, "\\", "/"))
			if !entry.Mode().IsRegular() || !runtimeFile(name) {
				continue
			}
			r, err := entry.Open()
			if err != nil {
				return err
			}
			err = writeFile(dir, name, r)
			r.Close()
			if err != nil {
				return err
			}
		}
		return nil
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	aliases := map[string]string{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := path.Base(h.Name)
		if !runtimeFile(name) {
			continue
		}
		switch h.Typeflag {
		case tar.TypeReg:
			if err := writeFile(dir, name, tr); err != nil {
				return err
			}
		case tar.TypeSymlink, tar.TypeLink:
			aliases[name] = path.Base(h.Linkname)
		}
	}
	// Resolve version chains such as libllama.so -> .so.1 -> .so.1.1.1.
	for name, target := range aliases {
		for hops := 0; aliases[target] != ""; hops++ {
			if hops >= len(aliases) {
				return fmt.Errorf("cyclic alias %s", name)
			}
			target = aliases[target]
		}
		if !runtimeFile(target) || !filepath.IsLocal(target) || strings.ContainsAny(name+target, "\\:") {
			return fmt.Errorf("invalid alias %s", name)
		}
		if err := os.Link(filepath.Join(dir, target), filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}
