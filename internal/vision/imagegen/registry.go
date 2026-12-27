package imagegen

import (
	"fmt"
	"net/http"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// New builds a native generation adapter. SDK routes return ErrUnsupported.
func New(provider *typ.Provider, model string) (Client, error) {
	return NewWithHTTPClient(provider, model, http.DefaultClient)
}

// NewWithHTTPClient lets native adapters borrow the provider transport.
func NewWithHTTPClient(provider *typ.Provider, model string, httpClient *http.Client) (Client, error) {
	if provider == nil {
		return nil, fmt.Errorf("imagegen: nil provider")
	}

	vendor := DetectVendor(provider)
	logrus.Debugf("[imagegen] provider %s (api_base=%s) detected vendor: %s", provider.Name, provider.APIBase, vendor)

	switch vendor {
	case VendorDashScope:
		return dashScopeWithHTTPClient(provider, httpClient)
	case VendorMinimax:
		return newMinimaxClient(provider)
	case VendorGoogle, VendorOpenRouter, VendorSiliconFlow, VendorTogether, VendorModelScope:
		if httpClient == nil {
			httpClient = http.DefaultClient
		}
		return &generationClient{provider: provider, vendor: vendor, httpClient: httpClient}, nil
	default:
		return nil, fmt.Errorf("%w: provider %s (api_base=%s)", ErrUnsupported, provider.Name, provider.APIBase)
	}
}
