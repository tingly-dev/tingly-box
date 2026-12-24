package project

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif" // DecodeConfig of the formats agents are shown
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
)

// ToolImagesDir holds the images tool results showed a project's agents
// (Claude Code's Read on an image file, a screenshot an MCP tool returned),
// one file per image named by its content's hash: the same picture read twice
// is stored once, and a stored file never changes. It sits beside the
// library, not in it, so the Library and the Files page stay the person's
// and send_file's (.design/tool-images.md).
func (l Layout) ToolImagesDir(projectID string) string {
	return filepath.Join(l.Dir(projectID), "tool-images")
}

// ToolImage is one image of a tool result, as its event's payload names it
// (`images`). The bytes are read through GET /projects/{id}/tool-images/{name}.
type ToolImage struct {
	// Name is the stored file: `<sha256 hex>.<ext>`.
	Name string `json:"name"`
	// Type is the MIME type.
	Type   string `json:"type"`
	Size   int64  `json:"size"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// toolImageExt is the extension of each image type Claude accepts; others
// are not stored.
var toolImageExt = map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp"}

var toolImageNameRe = regexp.MustCompile(`^[0-9a-f]{64}\.(png|jpg|gif|webp)$`)

// toolImageType is the MIME type a stored name says, "" for a name that is
// not one of ours.
func toolImageType(name string) string {
	if !toolImageNameRe.MatchString(name) {
		return ""
	}
	ext := filepath.Ext(name)[1:]
	for t, e := range toolImageExt {
		if e == ext {
			return t
		}
	}
	return ""
}

// SaveToolImages stores imgs for the project and returns what the event
// records of them. An image that cannot be stored is left out (logged): the
// call's row then shows it as it did before, an "[image]" mark in the output.
func (l Layout) SaveToolImages(projectID string, imgs []engine.Image) []ToolImage {
	if len(imgs) == 0 || projectID == "" {
		return nil
	}
	dir := l.ToolImagesDir(projectID)
	out := make([]ToolImage, 0, len(imgs))
	for _, img := range imgs {
		ext, ok := toolImageExt[img.MediaType]
		if !ok || len(img.Data) == 0 {
			continue
		}
		sum := sha256.Sum256(img.Data)
		name := hex.EncodeToString(sum[:]) + "." + ext
		if err := writeOnce(dir, name, img.Data); err != nil {
			logrus.WithError(err).WithField("project_id", projectID).Warn("projects: cannot store a tool result's image")
			continue
		}
		ti := ToolImage{Name: name, Type: img.MediaType, Size: int64(len(img.Data))}
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(img.Data)); err == nil {
			ti.Width, ti.Height = cfg.Width, cfg.Height
		}
		out = append(out, ti)
	}
	return out
}

// writeOnce writes data to dir/name unless it is there already, through a
// temporary file so a reader never sees half of it.
func writeOnce(dir, name string, data []byte) error {
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}

// ErrNoToolImage is a tool image name that is not one, or not stored.
var ErrNoToolImage = errors.New("no such image")

// OpenToolImage opens a stored tool image of the project. Only names
// SaveToolImages makes are accepted, so a request cannot reach anything else.
// A project deleted, or an image from before images were stored, is
// ErrNoToolImage.
func (l Layout) OpenToolImage(projectID, name string) (*os.File, fs.FileInfo, string, error) {
	typ := toolImageType(name)
	if typ == "" {
		return nil, nil, "", ErrNoToolImage
	}
	f, err := os.Open(filepath.Join(l.ToolImagesDir(projectID), name))
	if err != nil {
		return nil, nil, "", ErrNoToolImage
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, nil, "", ErrNoToolImage
	}
	return f, info, typ, nil
}

// withToolImages adds the stored images to a tool result's payload.
func withToolImages(payload string, imgs []ToolImage) string {
	if len(imgs) == 0 {
		return payload
	}
	pl := map[string]any{}
	if payload != "" {
		_ = json.Unmarshal([]byte(payload), &pl)
	}
	pl["images"] = imgs
	return jsonString(pl)
}

// imageSaver stores a tool result's images for one project; nil drops them.
type imageSaver func([]engine.Image) []ToolImage

func (l Layout) imagesOf(projectID string) imageSaver {
	return func(imgs []engine.Image) []ToolImage { return l.SaveToolImages(projectID, imgs) }
}
