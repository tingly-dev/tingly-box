package infer

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
)

const (
	// QwenSHA256 identifies the Qwen2.5 Q8_0 checkpoint used by the example.
	QwenSHA256  = "ca59ca7f13d0e15a8cfa77bd17e65d24f6844b554a7b6c12e07a5f89ff76844e"
	SmolID      = "smollm2-135m-instruct-q8-0"
	Qwen4BitID  = "qwen2.5-0.5b-instruct-q4-k-m"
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
	QwenSHA256: QwenID,
	"9465e63a22add5354d9bb4b99e90117043c7124007664907259bd16d043bb031": Qwen3ID,
}

// The decoder-specific additions must not expand the GoInfer allowlist.
var llamaOnly = map[string]string{
	"5a1395716f7913741cc51d98581b9b1228d80987a9f7d3664106742eb06bba83": SmolID,
	"74a4da8c9fdbcd15bd1f6d01d621410d31c6fc00986f5eb687824e7b93d7a9db": Qwen4BitID,
}

func checkpointID(path string) (string, error) { return identifyCheckpoint(path, "cpu") }
func identifyCheckpoint(path, backend string) (string, error) {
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
	if !ok && backend == "llama" {
		id, ok = llamaOnly[sum]
	}
	if !ok {
		return "", fmt.Errorf("unrecognized GGUF SHA-256 %s for %s", sum, path)
	}
	return id, nil
}

// Partial sequence removal requires a rewindable attention cache.
func supportsSequences(id string) bool {
	switch id {
	case QwenID, Qwen4BitID, Qwen3ID, SmolID:
		return true
	}
	return false
}
