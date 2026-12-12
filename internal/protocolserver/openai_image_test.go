package protocolserver

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/openai/openai-go/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/imagestore"
)

func TestPersistImageGeneration(t *testing.T) {
	pngBytes := []byte("\x89PNG\r\n\x1a\nfake-image-data")
	b64 := base64.StdEncoding.EncodeToString(pngBytes)

	t.Run("writes image and prompt under configDir/image", func(t *testing.T) {
		tmp := t.TempDir()
		h := &ProtocolHandler{deps: ProtocolHandlerDeps{Config: &config.Config{ConfigDir: tmp}}}

		req := &openai.ImageGenerateParams{
			Prompt: "a red bicycle",
			Model:  "gpt-image-1",
			Size:   openai.ImageGenerateParamsSize1024x1024,
		}
		resp := &openai.ImagesResponse{Data: []openai.Image{{B64JSON: b64}}}

		h.persistImageGeneration(context.Background(), req, resp)

		imageRoot := constant.GetImageDir(tmp)
		dirs, err := os.ReadDir(imageRoot)
		require.NoError(t, err)
		require.Len(t, dirs, 1, "expected a single month directory")
		assert.Equal(t, time.Now().Format(imagestore.MonthLayout), dirs[0].Name(), "new images go to image/YYYY-MM/")
		newName := regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]{8}\.(png|txt)$`)

		dateDir := filepath.Join(imageRoot, dirs[0].Name())
		entries, err := os.ReadDir(dateDir)
		require.NoError(t, err)

		var pngFiles, txtFiles int
		for _, e := range entries {
			assert.Regexp(t, newName, e.Name(), "YYYYMMDD-HHMMSS-<hex>")
			switch filepath.Ext(e.Name()) {
			case ".png":
				pngFiles++
				data, readErr := os.ReadFile(filepath.Join(dateDir, e.Name()))
				require.NoError(t, readErr)
				assert.Equal(t, pngBytes, data, "decoded image bytes should match")
			case ".txt":
				txtFiles++
				meta, readErr := os.ReadFile(filepath.Join(dateDir, e.Name()))
				require.NoError(t, readErr)
				assert.Contains(t, string(meta), "a red bicycle")
			}
		}
		assert.Equal(t, 1, pngFiles)
		assert.Equal(t, 1, txtFiles)
	})

	t.Run("writes multiple images under distinct names", func(t *testing.T) {
		tmp := t.TempDir()
		h := &ProtocolHandler{deps: ProtocolHandlerDeps{Config: &config.Config{ConfigDir: tmp}}}

		resp := &openai.ImagesResponse{Data: []openai.Image{{B64JSON: b64}, {B64JSON: b64}}}
		h.persistImageGeneration(context.Background(), &openai.ImageGenerateParams{Prompt: "x"}, resp)

		dirs, err := os.ReadDir(constant.GetImageDir(tmp))
		require.NoError(t, err)
		require.Len(t, dirs, 1)
		entries, err := os.ReadDir(filepath.Join(constant.GetImageDir(tmp), dirs[0].Name()))
		require.NoError(t, err)

		var pngFiles int
		for _, e := range entries {
			if filepath.Ext(e.Name()) == ".png" {
				pngFiles++
			}
		}
		assert.Equal(t, 2, pngFiles)
	})

	t.Run("same-second writes never overwrite each other", func(t *testing.T) {
		tmp := t.TempDir()
		h := &ProtocolHandler{deps: ProtocolHandlerDeps{Config: &config.Config{ConfigDir: tmp}}}

		resp := &openai.ImagesResponse{Data: []openai.Image{{B64JSON: b64}}}
		for i := 0; i < 3; i++ {
			h.persistImageGeneration(context.Background(), &openai.ImageGenerateParams{Prompt: "x"}, resp)
		}

		monthDir := imagestore.MonthDir(constant.GetImageDir(tmp), time.Now())
		var pngFiles, txtFiles int
		entries, err := os.ReadDir(monthDir)
		require.NoError(t, err)
		for _, e := range entries {
			switch filepath.Ext(e.Name()) {
			case ".png":
				pngFiles++
				assert.FileExists(t, filepath.Join(monthDir, strings.TrimSuffix(e.Name(), ".png")+".txt"), "each image keeps its own sidecar")
			case ".txt":
				txtFiles++
			}
		}
		assert.Equal(t, 3, pngFiles)
		assert.Equal(t, 3, txtFiles)
	})

	t.Run("legacy day directories are left readable next to the month directory", func(t *testing.T) {
		tmp := t.TempDir()
		imageRoot := constant.GetImageDir(tmp)
		legacy := filepath.Join(imageRoot, "20251031", "20251031-235959.png")
		require.NoError(t, os.MkdirAll(filepath.Dir(legacy), 0700))
		require.NoError(t, os.WriteFile(legacy, pngBytes, 0600))

		h := &ProtocolHandler{deps: ProtocolHandlerDeps{Config: &config.Config{ConfigDir: tmp}}}
		h.persistImageGeneration(context.Background(), &openai.ImageGenerateParams{Prompt: "x"}, &openai.ImagesResponse{Data: []openai.Image{{B64JSON: b64}}})

		data, err := os.ReadFile(legacy)
		require.NoError(t, err)
		assert.Equal(t, pngBytes, data)
		assert.DirExists(t, imagestore.MonthDir(imageRoot, time.Now()))
	})

	t.Run("skips images without base64 data", func(t *testing.T) {
		tmp := t.TempDir()
		h := &ProtocolHandler{deps: ProtocolHandlerDeps{Config: &config.Config{ConfigDir: tmp}}}

		resp := &openai.ImagesResponse{Data: []openai.Image{{URL: "https://example.com/x.png"}}}
		h.persistImageGeneration(context.Background(), &openai.ImageGenerateParams{Prompt: "x"}, resp)

		_, err := os.ReadDir(constant.GetImageDir(tmp))
		assert.True(t, os.IsNotExist(err), "no image directory should be created")
	})

	t.Run("no-op for empty response", func(t *testing.T) {
		tmp := t.TempDir()
		h := &ProtocolHandler{deps: ProtocolHandlerDeps{Config: &config.Config{ConfigDir: tmp}}}

		h.persistImageGeneration(context.Background(), &openai.ImageGenerateParams{}, &openai.ImagesResponse{})

		_, err := os.ReadDir(constant.GetImageDir(tmp))
		assert.True(t, os.IsNotExist(err))
	})
}
