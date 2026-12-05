// Package imagestore owns the on-disk layout of generated and edited images
// under configDir/image/.
//
// Layout (current): one directory per month, image/YYYY-MM/, holding
// YYYYMMDD-HHMMSS[-i][_n].png plus an optional same-stem .txt sidecar. The
// file name carries the full date and time, so a month directory never needs
// the day to tell two files apart; the _n suffix only appears when two
// writes land in the same second.
//
// Layout (legacy, before this package): one directory per day,
// image/YYYYMMDD/, same file names. Nothing in Tingly Box reads these files
// back (the playground history and the library live in the browser), so the
// legacy directories stay valid as they are; Migrate folds them into their
// month directories for users who want one tidy tree.
package imagestore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// MonthLayout names a month directory: "2006-01" reads as a month and can
// never be mistaken for a legacy YYYYMMDD day directory.
const MonthLayout = "2006-01"

// legacyDayLayout names the per-day directories written before the monthly
// layout.
const legacyDayLayout = "20060102"

// FileStampLayout is the time part of every image file name.
const FileStampLayout = "20060102-150405"

// MonthDir returns the directory images written at t go to.
func MonthDir(imageRoot string, t time.Time) string {
	return filepath.Join(imageRoot, t.Format(MonthLayout))
}

// maxSuffix bounds the _n search so a broken directory can't spin forever.
const maxSuffix = 10000

// CreateUnique creates dir/stem+ext exclusively, falling back to
// stem_2+ext, stem_3+ext, ... when the name is taken, and returns the open
// file and the stem it got. An image written in the same second as another
// one therefore never overwrites it. The caller closes the file.
func CreateUnique(dir, stem, ext string) (*os.File, string, error) {
	for n := 1; n <= maxSuffix; n++ {
		candidate := stem
		if n > 1 {
			candidate = fmt.Sprintf("%s_%d", stem, n)
		}
		f, err := os.OpenFile(filepath.Join(dir, candidate+ext), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			return f, candidate, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, "", err
		}
	}
	return nil, "", fmt.Errorf("no free name for %s%s in %s", stem, ext, dir)
}

// LegacyDayMonth reports whether name is a legacy per-day directory name
// (a valid YYYYMMDD date) and, if so, the month directory name it belongs to.
func LegacyDayMonth(name string) (string, bool) {
	if len(name) != len(legacyDayLayout) {
		return "", false
	}
	day, err := time.Parse(legacyDayLayout, name)
	if err != nil {
		return "", false
	}
	return day.Format(MonthLayout), true
}
