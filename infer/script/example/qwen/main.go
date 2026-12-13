// Run from infer with task example:qwen, or go run ./script/example/qwen.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"time"

	"github.com/tingly-dev/tingly-box/infer"
)

const checkpointURL = "https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct-GGUF/resolve/main/qwen2.5-0.5b-instruct-q8_0.gguf"

func main() {
	model := flag.String("model", ".local/qwen.gguf", "Qwen2.5 0.5B Instruct Q8_0 GGUF")
	prompt := flag.String("prompt", "请用一句话介绍自己。", "user message")
	fetch := flag.Bool("fetch", false, "download the example weights and exit")
	flag.Parse()
	if *fetch {
		if err := download(*model, checkpointURL); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := chat(*model, *prompt); err != nil {
		log.Fatal(err)
	}
}

func chat(path, prompt string) error {
	// Open checks the GGUF digest against Infer's catalog.
	r, err := infer.Open(path, infer.CPUOptions{})
	if os.IsNotExist(err) {
		return fmt.Errorf("%w (run task example:qwen:fetch or set MODEL)", err)
	}
	if err != nil {
		return err
	}
	defer r.Close()
	server := httptest.NewServer(r.Handler())
	defer server.Close()

	body, err := json.Marshal(map[string]any{
		"model":      infer.QwenID,
		"messages":   []map[string]string{{"role": "user", "content": prompt}},
		"max_tokens": 64,
	})
	if err != nil {
		return err
	}
	resp, err := server.Client().Post(server.URL+"/v1/chat/completions", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("%s: %s", resp.Status, data)
	}
	var reply struct {
		Choices []struct{ Message struct{ Content string } }
	}
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return err
	}
	if len(reply.Choices) == 0 {
		return fmt.Errorf("empty response")
	}
	fmt.Println(reply.Choices[0].Message.Content)
	return nil
}

func download(path, url string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("refusing to overwrite %s", path)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "qwen-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	fmt.Println("Downloading Qwen2.5 0.5B Q8_0 (~645 MiB)")
	client := &http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download: %s", resp.Status)
	}
	digest := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, digest), io.LimitReader(resp.Body, 800<<20)); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if fmt.Sprintf("%x", digest.Sum(nil)) != infer.QwenSHA256 {
		return fmt.Errorf("unexpected Qwen checkpoint SHA-256")
	}
	return os.Link(tmp.Name(), path)
}
