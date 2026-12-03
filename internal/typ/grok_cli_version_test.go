package typ

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGrokCLIVersionValidation(t *testing.T) {
	for _, tc := range []struct {
		version string
		valid   bool
	}{
		{"", true}, {"1.0.98", true}, {"2.14.100", true},
		{"1.2", false}, {"v1.2.3", false}, {"01.2.3", false},
		{"1.2.3-beta", false}, {" 1.2.3", false}, {"1.2.3\r\nX-Test: injected", false},
		{strings.Repeat("1", 33) + ".2.3", false},
	} {
		if err := ValidateGrokCLIVersion(tc.version); (err == nil) != tc.valid {
			t.Errorf("ValidateGrokCLIVersion(%q) = %v", tc.version, err)
		}
		value, _ := json.Marshal(tc.version)
		if err := ValidateFlagOverlay(FlagOverlay{"grok_cli_version": value}); (err == nil) != tc.valid {
			t.Errorf("probe overlay %q: %v", tc.version, err)
		}
	}
}
