package infer

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
)

const (
	InklingID   = "inkling-2-mini-iq2-xxs"
	QwenID      = "qwen2.5-0.5b-instruct"
	Qwen3ID     = "qwen3-0.6b"
	Qwen35ID    = "qwen3.5-0.8b"
	qwenContext = 2048
)

// The file name never determines which template or API identifier to use.
// Keep this allowlist small until each new checkpoint passes the live tests.
var checkpoints = map[string]string{
	"2f953a44281cf861b19ccfdb2ce65f7648e1e92bda4af3729893604fd907c544": InklingID,
	"0ad885ffd4bb022fc4f0d33a3308fa108ef8613159d3b3a67e23abca056b7a6c": Qwen35ID,
	"ca59ca7f13d0e15a8cfa77bd17e65d24f6844b554a7b6c12e07a5f89ff76844e": QwenID,
	"9465e63a22add5354d9bb4b99e90117043c7124007664907259bd16d043bb031": Qwen3ID,
}

func checkpointID(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("expected a regular GGUF file: %s", path)
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	sum := fmt.Sprintf("%x", h.Sum(nil))
	id, ok := checkpoints[sum]
	if !ok {
		return "", fmt.Errorf("unrecognized GGUF SHA-256 %s for %s", sum, path)
	}
	return id, nil
}
