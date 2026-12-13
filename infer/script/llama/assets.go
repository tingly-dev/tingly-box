package main

// Pinned from https://api.github.com/repos/ggml-org/llama.cpp/releases/tags/b13171.
// The CUDA packages also need the corresponding runtime archive.
type asset struct {
	name   string
	size   int64
	sha256 string
}

var packages = map[string][]asset{
	"linux-amd64-cpu": {
		{"llama-b13171-bin-ubuntu-x64.tar.gz", 23947989, "9dfd06783e12d2d03db426fa77497f380acea847b8b3ce1c24b9d6b11b401e9b"},
	},
	"linux-amd64-amd": {
		{"llama-b13171-bin-ubuntu-vulkan-x64.tar.gz", 36947787, "40233e459624654c2d05cc4e43df51c3072be4ac255e3d83e69380fe1a2708b0"},
	},
	"linux-amd64-cuda": {
		{"llama-b13171-bin-ubuntu-cuda-12.8-x64.tar.gz", 231041958, "cf3216ad10c759152cefae78fd99ed06c3463a0fbe0ca90d03acf237cf666742"},
		{"cudart-llama-b13171-bin-ubuntu-cuda-12.8-x64.tar.gz", 594373580, "ae71fc04fd352174d58f64280ffec8fef0b082e78abab54cf32b711581878699"},
	},
	"linux-arm64-cpu": {
		{"llama-b13171-bin-ubuntu-arm64.tar.gz", 19460825, "3e4742f96a224d3e28f5eddb9e35dbe69927e63f9abde50fd42231038c4e237d"},
	},
	"linux-arm64-amd": {
		{"llama-b13171-bin-ubuntu-vulkan-arm64.tar.gz", 29674076, "ca976ee4314b0555021d4592864b46f0529731bb13defbcd88d3b035d03c139f"},
	},
	"linux-arm64-cuda": {
		{"llama-b13171-bin-ubuntu-cuda-13.5-arm64.tar.gz", 229930218, "8d541a7fdb7d6fc4eda2a460a8b0caadf6739deabe4e6e7b949bdb6127404932"},
		{"cudart-llama-b13171-bin-ubuntu-cuda-13.5-arm64.tar.gz", 559873939, "ec5da12a4374a722bf03e002b48301eee1c59d754bf90e0493ffd70049a89101"},
	},
	"windows-amd64-cpu": {
		{"llama-b13171-bin-win-cpu-x64.zip", 25741203, "5d91f747a77f5418ba825ec7f6b7a51c31fdbada720a51ad6ba3c3982525fbef"},
	},
	"windows-amd64-amd": {
		{"llama-b13171-bin-win-vulkan-x64.zip", 39010051, "71436f810fce3195ce5f90603184cc14da31f5401c60d1624ef8c723ff74a0cd"},
	},
	"windows-amd64-cuda": {
		{"llama-b13171-bin-win-cuda-12.4-x64.zip", 377856069, "eeb76673d161f9711eccc069628d922ed2e21447f9204908a8b51c48bf07207b"},
		{"cudart-llama-bin-win-cuda-12.4-x64.zip", 391443627, "8c79a9b226de4b3cacfd1f83d24f962d0773be79f1e7b75c6af4ded7e32ae1d6"},
	},
	"windows-arm64-cpu": {
		{"llama-b13171-bin-win-cpu-arm64.zip", 13681975, "ce9979d10ef19cda45ffcec16fe32ccb390ab25b3316ddf2ccf4246cbbd12c98"},
	},
	"windows-arm64-amd": {
		{"llama-b13171-bin-win-vulkan-arm64.zip", 26506542, "4c2ad3b5f810514ab27c8ff7de22aa9d43df7abda6717867481056d79605c225"},
	},
	"windows-arm64-cuda": {
		{"llama-b13171-bin-win-cuda-13.5-arm64.zip", 223212747, "2a32965252bfd22afe5caebead355a2deebc70c95a600944c1f4e0689f295ca9"},
		{"cudart-llama-bin-win-cuda-13.5-arm64.zip", 278821062, "f89e7b2457f627d052dd99f42205ddfd01964454809754cdc649cffc74320dca"},
	},
	"darwin-amd64-cpu": {
		{"llama-b13171-bin-macos-x64.tar.gz", 12864698, "bae9cd399cb4d676a85c736edbc7c0ef4e186a5be615efd0b8d17bdaaff04b86"},
	},
	"darwin-amd64-metal": {
		{"llama-b13171-bin-macos-x64.tar.gz", 12864698, "bae9cd399cb4d676a85c736edbc7c0ef4e186a5be615efd0b8d17bdaaff04b86"},
	},
	"darwin-arm64-cpu": {
		{"llama-b13171-bin-macos-arm64.tar.gz", 17281988, "2aabc6be47f7287c30c734c6af2118a765b8e1db17bde84af3a34c134561d84b"},
	},
	"darwin-arm64-metal": {
		{"llama-b13171-bin-macos-arm64.tar.gz", 17281988, "2aabc6be47f7287c30c734c6af2118a765b8e1db17bde84af3a34c134561d84b"},
	},
}
