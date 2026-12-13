package main

import (
	"testing"

	"github.com/tingly-dev/tingly-box/infer"
)

func TestProfileDevice(t *testing.T) {
	devices := []infer.LlamaGPU{
		{Name: "Vulkan0", Backend: "Vulkan", Description: "Intel Arc"},
		{Name: "CUDA0", Backend: "CUDA"},
		{Name: "Vulkan1", Backend: "Vulkan", Description: "AMD Radeon RX"},
		{Name: "Metal0", Backend: "Metal"},
		{Name: "ROCm0", Backend: "ROCm"},
	}
	for _, tc := range []struct{ profile, name, want string }{
		{"amd", "", "Vulkan1"}, {"amd", "ROCm0", "ROCm0"}, {"amd", "CUDA0", ""}, {"amd", "Vulkan0", ""},
		{"cuda", "", "CUDA0"}, {"metal", "", "Metal0"}, {"cuda", "CUDA1", ""},
	} {
		got, err := profileDevice(tc.profile, tc.name, devices)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("%+v: got %q, %v", tc, got, err)
		}
	}
}

func TestLibraryDiscovery(t *testing.T) {
	t.Chdir(t.TempDir())
	if dir, err := resolveLibrary("auto", false); dir != "" || err != nil {
		t.Fatal(dir, err)
	}
	if _, err := resolveLibrary("auto", true); err == nil {
		t.Fatal("required pack absent")
	}
	if dir, err := resolveLibrary("custom", true); err != nil || dir != "custom" {
		t.Fatal(dir, err)
	}
}
