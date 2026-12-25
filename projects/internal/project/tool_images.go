package project

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// toolImageExt is the extension of each image type Claude is shown; other
// types are not stored.
var toolImageExt = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

// saveToolImages stores the images a tool result showed the agent (Claude
// Code's Read on an image file, a screenshot an MCP tool returned) as uploads
// of the project, and returns them as the result's attachments
// (.design/tool-images.md). Each is `uploads/<first 12 hex of its sha256>-<name>`:
// the upload id is the content's hash, so the same picture read again under
// the same name is the file already there, not a copy. An image that cannot be
// stored is left out (logged); its "[image]" mark stays in the output.
func (l Layout) saveToolImages(projectID string, imgs []engine.Image) []Attachment {
	if len(imgs) == 0 || projectID == "" {
		return nil
	}
	out := make([]Attachment, 0, len(imgs))
	for i, img := range imgs {
		ext, ok := toolImageExt[img.MediaType]
		if !ok || len(img.Data) == 0 {
			continue
		}
		a, err := l.saveToolImage(projectID, toolImageName(img.Name, ext, i, len(imgs)), img)
		if err != nil {
			logrus.WithError(err).WithField("project_id", projectID).Warn("projects: cannot store a tool result's image")
			continue
		}
		out = append(out, a)
	}
	return out
}

// toolImageName is the name an image is stored under: the file the tool read,
// or image.png (image-1.png, image-2.png… when the result has several). A
// read name whose extension is not the image's own keeps its stem.
func toolImageName(read, ext string, i, n int) string {
	stem := "image"
	if n > 1 {
		stem = fmt.Sprintf("image-%d", i+1)
	}
	if read != "" {
		e := strings.ToLower(filepath.Ext(read))
		if e == ext || (ext == ".jpg" && e == ".jpeg") {
			return read
		}
		if s := strings.TrimSuffix(read, filepath.Ext(read)); s != "" && n == 1 {
			stem = s
		}
	}
	return stem + ext
}

func (l Layout) saveToolImage(projectID, name string, img engine.Image) (Attachment, error) {
	name = cleanUploadName(name)
	sum := sha256.Sum256(img.Data)
	rel := UploadsDir + "/" + hex.EncodeToString(sum[:idLen/2]) + "-" + name
	_, err := l.WriteLibraryFile(projectID, rel, bytes.NewReader(img.Data), true)
	if errors.Is(err, fs.ErrExist) {
		// Most likely the same picture read before. The id is 48 bits of the
		// hash, so check the bytes; anything else there gets a random id.
		if l.sameLibraryFile(projectID, rel, img.Data) {
			err = nil
		} else {
			return l.SaveAttachment(projectID, name, bytes.NewReader(img.Data), 0)
		}
	}
	if err != nil {
		_ = l.RemoveLibraryFile(projectID, rel)
		return Attachment{}, err
	}
	return Attachment{Name: name, Path: rel, Type: img.MediaType, Size: int64(len(img.Data))}, nil
}

// sameLibraryFile reports whether the library file at rel holds exactly data.
func (l Layout) sameLibraryFile(projectID, rel string, data []byte) bool {
	f, info, err := l.OpenLibraryFile(projectID, rel)
	if err != nil {
		return false
	}
	defer f.Close()
	if info.Size() != int64(len(data)) {
		return false
	}
	got, err := io.ReadAll(f)
	return err == nil && bytes.Equal(got, data)
}

// withToolImages adds the stored images to a tool result's payload, as the
// attachments a message carries.
func withToolImages(payload string, atts []Attachment) string {
	if len(atts) == 0 {
		return payload
	}
	pl := map[string]any{}
	if payload != "" {
		_ = json.Unmarshal([]byte(payload), &pl)
	}
	pl["attachments"] = atts
	return utils.JSONString(pl)
}

// imageSaver stores a tool result's images for one project; nil drops them.
type imageSaver func([]engine.Image) []Attachment

func (l Layout) imagesOf(projectID string) imageSaver {
	return func(imgs []engine.Image) []Attachment { return l.saveToolImages(projectID, imgs) }
}
