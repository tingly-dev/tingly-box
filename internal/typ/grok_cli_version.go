package typ

import (
	"fmt"
	"regexp"
)

var grokCLIVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// ValidateGrokCLIVersion accepts an unset override or a numeric CLI release.
// Check at write time and again in the client for configurations loaded from disk.
func ValidateGrokCLIVersion(version string) error {
	if version != "" && (len(version) > 32 || !grokCLIVersionPattern.MatchString(version)) {
		return fmt.Errorf("grok_cli_version must be empty or a version such as 1.0.98")
	}
	return nil
}
