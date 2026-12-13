package infer

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// LlamaGPU describes a local GGML device. Memory is a snapshot before loading.
type LlamaGPU struct {
	Name                  string
	Backend               string
	Description           string
	FreeBytes, TotalBytes uint64
	handle                llama.GGMLBackendDevice
}

// LlamaGPUs loads the same trusted dynamic libraries used by Open.
// SupportsGpuOffload alone is insufficient because RPC can also enable it.
func LlamaGPUs(lib string) ([]LlamaGPU, error) {
	if err := initLlama(lib); err != nil {
		return nil, err
	}
	var devices []LlamaGPU
	if !llama.SupportsGpuOffload() {
		return devices, nil
	}
	for i := range llama.GGMLBackendDeviceCount() {
		d := llama.GGMLBackendDeviceGet(i)
		kind := llama.GGMLBackendDevType(d)
		if kind != llama.GGMLBackendDeviceTypeGPU && kind != llama.GGMLBackendDeviceTypeIGPU {
			continue
		}
		reg := llama.GGMLBackendRegName(llama.GGMLBackendDeviceBackendReg(d))
		if strings.EqualFold(reg, "RPC") {
			continue
		}
		free, total := llama.GGMLBackendDeviceMemory(d)
		devices = append(devices, LlamaGPU{Name: llama.GGMLBackendDeviceName(d), Description: llama.GGMLBackendDeviceDescription(d), Backend: reg, FreeBytes: free, TotalBytes: total, handle: d})
	}
	return devices, nil
}

func (o CPUOptions) validateOffload() error {
	if o.VRAM != nil && (o.GPULayers == 0 || o.VRAM.limit == 0) {
		return errors.New("VRAM budget requires GPU offload and a valid budget")
	}
	if o.GPULayers == 0 && o.GPUDevice == "" {
		return nil
	}
	if o.Backend != "llama" {
		return errors.New("gpu-layers and gpu-device require the llama backend")
	}
	if o.GPULayers == 0 {
		return errors.New("gpu-device requires nonzero gpu-layers")
	}
	if o.GPULayers < -1 || o.GPULayers > 65535 {
		return errors.New("gpu-layers must be -1, 0 or 1..65535")
	}
	if o.Parallel > 1 && !o.Batch {
		return errors.New("llama GPU requires parallel=1 or batching")
	}
	return nil
}

func selectGPU(devices []LlamaGPU, name string) (LlamaGPU, error) {
	for _, d := range devices {
		if name == "" || d.Name == name {
			return d, nil
		}
	}
	return LlamaGPU{}, fmt.Errorf("no matching local llama GPU (%q), check -list-gpus and -lib", name)
}

func configureGPU(p *llama.ModelParams, device llama.GGMLBackendDevice, layers int) ([]llama.GGMLBackendDevice, error) {
	if device == 0 {
		return nil, errors.New("missing llama GPU handle")
	}
	list := []llama.GGMLBackendDevice{device, 0}
	if err := p.SetDevices(list); err != nil {
		return nil, err
	}
	p.SplitMode = llama.SplitModeNone
	p.MainGpu = 0 // index within the selected, NULL-terminated list
	p.NGpuLayers = int32(layers)
	if layers == -1 {
		p.NGpuLayers = 65535
	}
	return list, nil
}

func loadLlamaWeights(path string, o CPUOptions) (llama.Model, string, *reservation, error) {
	p := llama.ModelDefaultParams()
	if o.GPULayers == 0 {
		p.SetCPUOnly()
		model, err := llama.ModelLoadFromFile(path, p)
		return model, "", nil, err
	}
	devices, err := LlamaGPUs(o.Library)
	if err != nil {
		return 0, "", nil, err
	}
	gpu, err := selectGPU(devices, o.GPUDevice)
	if err != nil {
		return 0, "", nil, err
	}
	list, err := configureGPU(&p, gpu.handle, o.GPULayers)
	if err != nil {
		return 0, "", nil, err
	}
	var weights *reservation
	if o.VRAM != nil {
		info, err := os.Stat(path)
		if err != nil {
			return 0, "", nil, err
		}
		a := &deviceAccount{budget: o.VRAM, name: gpu.Name, freeBytes: func() uint64 { free, _ := llama.GGMLBackendDeviceMemory(gpu.handle); return free }}
		weights, err = a.reserve((uint64(info.Size())+(1<<20)-1)>>20, o.VRAM.context)
		if err != nil {
			return 0, "", nil, err
		}
	}
	// SetDevices stores a uintptr, so retain the backing array across the FFI call.
	var pin runtime.Pinner
	pin.Pin(&list[0])
	defer pin.Unpin()
	model, err := llama.ModelLoadFromFile(path, p)
	if err != nil {
		weights.release()
		return 0, "", nil, fmt.Errorf("load on %s: %w", gpu.Name, err)
	}
	return model, gpu.Name, weights, nil
}
