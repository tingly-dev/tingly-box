// Package imagestore owns the on-disk layout of generated and edited images
// under configDir/image/.
//
// Layout (current): one directory per month, image/YYYY-MM/, holding
// YYYYMMDD-HHMMSS-<hex>.<image extension> plus an optional same-stem .txt sidecar: the
// date and time to the second, then 8 random hex characters from a UUID, so
// the name sorts by time and never depends on the timestamp alone to be
// unique.
//
// Layout (legacy, before this package): one directory per day,
// image/YYYYMMDD/, holding YYYYMMDD-HHMMSS[-i].png. Nothing in Tingly Box
// reads these files back (the playground history and the library live in the
// browser), so the legacy directories stay valid as they are; Migrate folds
// them into their month directories for users who want one tidy tree.
package imagestore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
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

// maxAttempts bounds the retry on a name clash, which with 32 random bits
// should never happen twice in a row.
const maxAttempts = 16

// shortHex returns 8 random hex characters: the first group of a random
// (version 4) UUID.
func shortHex() string {
	return uuid.NewString()[:8]
}

// NewStem returns the file name, without extension, for an image saved at t:
// YYYYMMDD-HHMMSS-<hex>.
func NewStem(t time.Time) string {
	return t.Format(FileStampLayout) + "-" + shortHex()
}

// CreateNew creates dir/<NewStem(t)>+ext exclusively and returns the open
// file and the stem it got, drawing a new random part if the name is somehow
// taken, so a write never overwrites an earlier image. The caller closes the
// file.
func CreateNew(dir string, t time.Time, ext string) (*os.File, string, error) {
	for attempt := 0; attempt < maxAttempts; attempt++ {
		stem := NewStem(t)
		f, err := os.OpenFile(filepath.Join(dir, stem+ext), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			return f, stem, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, "", err
		}
	}
	return nil, "", fmt.Errorf("no free image name in %s", dir)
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
