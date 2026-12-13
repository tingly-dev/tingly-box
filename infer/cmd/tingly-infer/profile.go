package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/tingly-dev/tingly-box/infer"
	"github.com/tingly-dev/tingly-box/infer/internal/llamapack"
)

// Taskfile sets this at link time. Plain go build retains the existing defaults.
var deviceProfile = "cpu"

func profileDevice(profile, name string, devices []infer.LlamaGPU) (string, error) {
	for _, d := range devices {
		if name != "" && name != d.Name {
			continue
		}
		backend := strings.ToLower(d.Backend)
		// GGML_METAL_NAME in b13171 is "MTL". Keep the exact device ID for offload.
		if backend == "mtl" {
			backend = "metal"
		}
		desc := strings.ToLower(d.Description)
		switch profile {
		case "amd":
			amd := strings.Contains(desc, "amd") || strings.Contains(desc, "radeon") ||
				strings.Contains(desc, "advanced micro devices")
			if backend == "hip" || backend == "rocm" || (backend == "vulkan" && amd) {
				return d.Name, nil
			}
		case "cuda", "metal":
			if backend == profile {
				return d.Name, nil
			}
		}
	}
	if len(devices) == 0 {
		return "", fmt.Errorf("llama.cpp reported no local GPUs for %s; check the loaded library and GPU access", profile)
	}
	available := make([]string, 0, len(devices))
	for _, d := range devices {
		available = append(available, fmt.Sprintf("%s [%s]", d.Name, d.Backend))
	}
	if name == "" {
		name = "auto"
	}
	return "", fmt.Errorf("no matching %s GPU (device %q), detected %s", profile, name, strings.Join(available, ", "))
}

// Auto-discovery is opt-in for direct CLI users, and enabled by task start.
// Plain CPU starts may use GoInfer when no managed pack exists.
func resolveLibrary(lib string, required bool) (string, error) {
	if lib == "none" {
		if required {
			return "", fmt.Errorf("LIB=none disables the required llama.cpp runtime")
		}
		return "", nil
	}
	if lib != "auto" {
		return lib, nil
	}
	target := runtime.GOOS + "-" + runtime.GOARCH + "-" + deviceProfile
	dir := llamapack.Dir(target)
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		if !required {
			return "", nil
		}
		return "", fmt.Errorf("missing %s: run task llama:fetch for the same TARGET or set LIB", dir)
	} else if err != nil {
		return "", err
	}
	if err := llamapack.Verify(dir, target); err != nil {
		return "", fmt.Errorf("verify %s: %w", dir, err)
	}
	return dir, nil
}
