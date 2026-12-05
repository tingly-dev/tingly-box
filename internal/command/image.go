package command

import (
	"fmt"
	"io"
	"os"

	"github.com/tingly-dev/tingly-box/internal/app"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/imagestore"
)

// ImageCmdKong groups maintenance of the locally persisted generated images
// (configDir/image/).
type ImageCmdKong struct {
	MigrateLayout ImageMigrateLayoutCmdKong `kong:"cmd,name='migrate-layout',help='Fold legacy per-day image folders (image/YYYYMMDD/) into per-month folders (image/YYYY-MM/)'"`
}

// ImageMigrateLayoutCmdKong moves images saved by older builds, one folder per
// day, into the one-folder-per-month layout new images are written to. Purely
// cosmetic — nothing reads the day folders back — so it is optional, and safe
// to run again. Touches files only: it never opens the database.
type ImageMigrateLayoutCmdKong struct {
	DryRun bool `kong:"flag,name='dry-run',help='List what would move without changing anything'"`
}

// Run executes the image migrate-layout command.
func (c *ImageMigrateLayoutCmdKong) Run(appManager *app.AppManager) error {
	root := constant.GetImageDir(appManager.ConfigDir())
	report, err := imagestore.Migrate(root, c.DryRun)
	if report != nil {
		printImageMigrateReport(os.Stdout, root, report)
	}
	return err
}

func printImageMigrateReport(w io.Writer, root string, report *imagestore.MigrateReport) {
	verb, dupVerb, dirVerb := "moved", "removed duplicate", "removed empty folder"
	if report.DryRun {
		verb, dupVerb, dirVerb = "would move", "would remove duplicate", "would remove folder"
	}
	if len(report.Moves) == 0 && len(report.Duplicates) == 0 && len(report.RemovedDirs) == 0 {
		fmt.Fprintf(w, "No per-day image folders under %s; nothing to migrate.\n", root)
		return
	}
	for _, m := range report.Moves {
		fmt.Fprintf(w, "%s %s -> %s\n", verb, m.From, m.To)
	}
	for _, d := range report.Duplicates {
		fmt.Fprintf(w, "%s %s\n", dupVerb, d)
	}
	for _, d := range report.RemovedDirs {
		fmt.Fprintf(w, "%s %s\n", dirVerb, d)
	}
	fmt.Fprintf(w, "%d file(s) %s, %d duplicate(s), %d folder(s).\n", len(report.Moves), verb, len(report.Duplicates), len(report.RemovedDirs))
	if report.DryRun {
		fmt.Fprintln(w, "Dry run: nothing changed. Run again without --dry-run to apply.")
	}
}
