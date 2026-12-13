//go:build !infer

package client

import (
	"errors"
	"os"

	"github.com/tingly-dev/tingly-box/internal/typ"
)

type nativeSlot struct{}

func (*nativeSlot) client(*typ.Provider) OpenAIClientInterface { return nil }

func ProbeNative(string) (string, error) {
	return "", errors.New("build Tingly Box with native.work and -tags infer")
}
func (*ClientPool) StartNative() (func(), error) {
	if os.Getenv("TINGLY_INFER_MODEL") != "" {
		_, err := ProbeNative("")
		return nil, err
	}
	return func() {}, nil
}
