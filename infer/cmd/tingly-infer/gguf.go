//go:build gguf

package main

import "github.com/tingly-dev/tingly-box/infer"

func init() {
	openGGUF = func(lib, path string) (nativeModel, error) { return infer.LoadQwen(lib, path) }
}
