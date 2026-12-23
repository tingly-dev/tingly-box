package command

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/app"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/imagestore"
)

func TestImageMigrateLayoutCmd(t *testing.T) {
	configDir := t.TempDir()
	root := constant.GetImageDir(configDir)
	legacy := filepath.Join(root, "20261201", "20261201-120000.png")
	require.NoError(t, os.MkdirAll(filepath.Dir(legacy), 0700))
	require.NoError(t, os.WriteFile(legacy, []byte("png"), 0600))
	am := app.NewLazyAppManager(configDir, func(err error) { t.Fatalf("config init: %v", err) })

	require.NoError(t, (&ImageMigrateLayoutCmdKong{DryRun: true}).Run(am))
	assert.FileExists(t, legacy, "dry run leaves files in place")

	require.NoError(t, (&ImageMigrateLayoutCmdKong{}).Run(am))
	assert.NoDirExists(t, filepath.Dir(legacy))
	assert.FileExists(t, filepath.Join(root, "2026-12", "20261201-120000.png"))
	assert.False(t, am.Initialized(), "migrating images must not open the config/database")
}

func TestPrintImageMigrateReport(t *testing.T) {
	var out bytes.Buffer
	printImageMigrateReport(&out, "/r", &imagestore.MigrateReport{})
	assert.Contains(t, out.String(), "nothing to migrate")

	out.Reset()
	printImageMigrateReport(&out, "/r", &imagestore.MigrateReport{
		DryRun:      true,
		Moves:       []imagestore.Move{{From: "/r/20261201/a.png", To: "/r/2026-12/a.png"}},
		RemovedDirs: []string{"/r/20261201"},
	})
	assert.Contains(t, out.String(), "would move /r/20261201/a.png -> /r/2026-12/a.png")
	assert.Contains(t, out.String(), "Dry run: nothing changed")
}
