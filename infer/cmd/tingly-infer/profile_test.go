package main

import (
	"strings"
	"testing"

	"github.com/tingly-dev/tingly-box/infer"
	"github.com/tingly-dev/tingly-box/infer/profile"
)

func TestProfileDevice(t *testing.T) {
	devices := []infer.LlamaGPU{
		{Name: "Vulkan0", Backend: "Vulkan", Description: "Intel Arc"},
		{Name: "CUDA0", Backend: "CUDA"},
		{Name: "Vulkan1", Backend: "Vulkan", Description: "AMD Radeon RX"},
		{Name: "MTL0", Backend: "MTL"},
		{Name: "Metal0", Backend: "Metal"},
		{Name: "ROCm0", Backend: "ROCm"},
	}
	for _, tc := range []struct{ profile, name, want string }{
		{"amd", "", "Vulkan1"}, {"amd", "ROCm0", "ROCm0"}, {"amd", "CUDA0", ""}, {"amd", "Vulkan0", ""},
		{"cuda", "", "CUDA0"}, {"metal", "", "MTL0"}, {"metal", "MTL0", "MTL0"}, {"metal", "Metal0", "Metal0"}, {"metal", "CUDA0", ""}, {"cuda", "MTL0", ""}, {"cuda", "CUDA1", ""},
	} {
		got, err := profile.Device(tc.profile, tc.name, devices)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("%+v: got %q, %v", tc, got, err)
		}
	}
}

func TestLibraryDiscovery(t *testing.T) {
	t.Chdir(t.TempDir())
	if dir, err := profile.Library(deviceProfile, "auto", false); dir != "" || err != nil {
		t.Fatal(dir, err)
	}
	if _, err := profile.Library(deviceProfile, "auto", true); err == nil {
		t.Fatal("required pack absent")
	}
	if dir, err := profile.Library(deviceProfile, "custom", true); err != nil || dir != "custom" {
		t.Fatal(dir, err)
	}
}

func TestProfileDeviceDiagnostics(t *testing.T) {
	if _, err := profile.Device("metal", "", nil); err == nil || !strings.Contains(err.Error(), "no local GPUs") {
		t.Fatal(err)
	}
	if _, err := profile.Device("metal", "MTL1", []infer.LlamaGPU{{Name: "MTL0", Backend: "MTL"}}); err == nil || !strings.Contains(err.Error(), "MTL0 [MTL]") {
		t.Fatal(err)
	}
}
