package imagegen

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/gif"
	"testing"

	"github.com/openai/openai-go/v4"
	"github.com/stretchr/testify/require"
)

func TestOutputRejectStaticOrTruncatedGIF(t *testing.T) {
	frame := image.NewPaletted(image.Rect(0, 0, 1, 1), color.Palette{color.Black, color.White})
	var buf bytes.Buffer
	require.NoError(t, gif.Encode(&buf, frame, nil))
	check := func(b []byte) error {
		_, err := CheckedOutput("gif", &openai.ImagesResponse{Data: []openai.Image{{B64JSON: base64.StdEncoding.EncodeToString(b)}}}, nil)
		return err
	}
	require.ErrorContains(t, check(buf.Bytes()), "animated GIF")
	buf.Reset()
	require.NoError(t, gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{frame, frame}, Delay: []int{10, 10}}))
	for i := 0; i < buf.Len(); i++ {
		require.Error(t, check(buf.Bytes()[:i]))
	}
	require.NoError(t, check(buf.Bytes()))
}

func TestOutputSVGRoot(t *testing.T) {
	require.Equal(t, "image/svg+xml", OutputMIME([]byte("\ufeff<?xml version=\"1.0\"?>\n<!--header--><svg/>")))
	for _, other := range []string{`<html><svg/></html>`, `<svg xmlns="urn:other"/>`, `plain text <svg/>`, `<svgx/>`} {
		require.Empty(t, OutputExtension(OutputMIME([]byte(other))))
	}
}
