package main

import (
	"fmt"
	"strings"

	"github.com/tingly-dev/tingly-box/infer"
)

// Taskfile sets this at link time. Plain go build retains the existing defaults.
var deviceProfile = "cpu"

func profileDevice(profile, name string, devices []infer.LlamaGPU) (string, error) {
	for _, d := range devices {
		if name != "" && name != d.Name {
			continue
		}
		backend := strings.ToLower(d.Backend)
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
	return "", fmt.Errorf("no matching %s GPU (device %q), check -lib and -list-gpus", profile, name)
}
