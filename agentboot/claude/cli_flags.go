package claude

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
)

// flagPromptSuggestions makes Claude Code write a prompt_suggestion line after
// each turn (stream-json only). Older CLIs reject it as an unknown option.
const flagPromptSuggestions = "--prompt-suggestions"

// helpProbeTimeout bounds one `claude --help` run (it takes ~0.2 s).
const helpProbeTimeout = 10 * time.Second

// flagKey identifies one binary build: an auto-update rewrites the file, so
// its size and modification time change and the binary is asked again.
type flagKey struct {
	path, flag string
	size       int64
	mod        time.Time
}

// listsFlag reports whether binary's --help lists flag. An optional flag is
// passed only when it does: a CLI too old for it would refuse to start. The
// answer is cached per binary build; a failed probe counts as not listed.
func (d *Driver) listsFlag(ctx context.Context, binary, flag string) bool {
	key := flagKey{path: binary, flag: flag}
	path := binary
	if p, err := exec.LookPath(binary); err == nil {
		path = p
	}
	if fi, err := os.Stat(path); err == nil {
		key.size, key.mod = fi.Size(), fi.ModTime()
	}
	if v, ok := d.flags.Load(key); ok {
		return v.(bool)
	}
	listed, err := helpLists(ctx, path, flag)
	if err != nil {
		logrus.WithError(err).Debugf("claude: cannot tell whether %s supports %s", binary, flag)
	}
	d.flags.Store(key, listed)
	return listed
}

func helpLists(ctx context.Context, path, flag string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, helpProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--help")
	// --help prints and exits; it must not wait on our stdin or update itself.
	cmd.Env = append(os.Environ(), "DISABLE_AUTOUPDATER=1")
	out, err := cmd.Output()
	if err != nil {
		return false, fmt.Errorf("%s --help: %w", path, err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) > 0 && strings.TrimSuffix(f[0], ",") == flag {
			return true, nil
		}
	}
	return false, nil
}
