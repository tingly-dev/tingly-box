// Package llamapack locates and checks Task-managed native libraries.
package llamapack

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

const Version = "b13171"
const receipt = ".sha256.json"

func Dir(target string) string { return filepath.Join("lib", Version, target) }

// Fingerprint the entire flat directory, including backend plugins that GGML
// may load automatically. The operator must control the directory and receipt.
func snapshot(dir, target string) (map[string]string, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	sums := map[string]string{}
	for _, f := range files {
		name := f.Name()
		if name == receipt {
			continue
		}
		if !f.Type().IsRegular() {
			return nil, fmt.Errorf("unexpected entry %s", name)
		}
		file, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		h := sha256.New()
		_, err = io.Copy(h, file)
		file.Close()
		if err != nil {
			return nil, err
		}
		sums[name] = fmt.Sprintf("%x", h.Sum(nil))
	}
	main := "libllama.so"
	if strings.HasPrefix(target, "darwin-") {
		main = "libllama.dylib"
	}
	if strings.HasPrefix(target, "windows-") {
		main = "llama.dll"
	}
	if sums[main] == "" {
		return nil, fmt.Errorf("missing %s in %s", main, dir)
	}
	return sums, nil
}

func Seal(dir, target string) error {
	sums, err := snapshot(dir, target)
	if err != nil {
		return err
	}
	data, err := json.Marshal(sums)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, receipt), data, 0644)
}

func Verify(dir, target string) error {
	data, err := os.ReadFile(filepath.Join(dir, receipt))
	if err != nil {
		return err
	}
	var expected map[string]string
	if err := json.Unmarshal(data, &expected); err != nil {
		return err
	}
	actual, err := snapshot(dir, target)
	if err != nil {
		return err
	}
	if !maps.Equal(expected, actual) {
		return fmt.Errorf("library files changed in %s", dir)
	}
	return nil
}
