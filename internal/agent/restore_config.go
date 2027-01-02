package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrUnknownRestoreConfigType is returned when a config type is not one of the
// restorable config files (see restorableConfigs).
var ErrUnknownRestoreConfigType = errors.New("unknown config type")

// ErrInvalidBackup marks a restore or delete request the caller got wrong:
// the path is not a backup of the config file, the backup does not exist,
// or its content fails validation. I/O failures on the live config are not
// wrapped in it.
var ErrInvalidBackup = errors.New("invalid backup")

// RestorableConfig describes a single config file whose on-disk backups Quick
// Apply can list, restore from and clean up.
type RestorableConfig struct {
	// Type is the API config type (claude_settings, claude_onboarding, opencode).
	Type string
	// DisplayPath is the "~"-based path shown to users.
	DisplayPath string
	// JSON marks the file format: a backup must parse as JSON before it is
	// restored over the live config.
	JSON bool
}

// restorableConfigs is the registry served by the backup restore API.
var restorableConfigs = []RestorableConfig{
	{Type: "claude_settings", DisplayPath: "~/.claude/settings.json", JSON: true},
	{Type: "claude_onboarding", DisplayPath: "~/.claude.json", JSON: true},
	{Type: "opencode", DisplayPath: "~/.config/opencode/opencode.json", JSON: true},
}

// LookupRestorableConfig resolves a config type from the backup restore API.
func LookupRestorableConfig(configType string) (RestorableConfig, bool) {
	for _, rc := range restorableConfigs {
		if rc.Type == configType {
			return rc, true
		}
	}
	return RestorableConfig{}, false
}

// ConfigBackupInfo describes one backup of a restorable config file.
type ConfigBackupInfo struct {
	Path      string    `json:"path"`
	Timestamp time.Time `json:"timestamp"`
	Size      int64     `json:"size"`
	// IsRestorable is false when the backup is unreadable or fails the
	// config type's content validation (JSON parse).
	IsRestorable bool `json:"isRestorable"`
}

// resolveConfigPath expands the display path of a restorable config file.
func (rc RestorableConfig) resolvePath() (string, error) {
	return ExpandConfigPath(rc.DisplayPath)
}

// ListConfigBackups lists the backups of configType, newest first. A config
// type without a backup directory yet returns an empty list, not an error.
func ListConfigBackups(configType string) (RestorableConfig, []ConfigBackupInfo, error) {
	rc, ok := LookupRestorableConfig(configType)
	if !ok {
		return RestorableConfig{}, nil, fmt.Errorf("%w: %s", ErrUnknownRestoreConfigType, configType)
	}
	realPath, err := rc.resolvePath()
	if err != nil {
		return rc, nil, err
	}
	backups, err := ListBackups(realPath)
	if err != nil {
		return rc, nil, err
	}
	out := make([]ConfigBackupInfo, 0, len(backups))
	for _, b := range backups {
		info := ConfigBackupInfo{Path: b.Path, Timestamp: b.Timestamp}
		if st, statErr := os.Stat(b.Path); statErr == nil && st.Mode().IsRegular() {
			info.Size = st.Size()
			info.IsRestorable = validateBackupContent(b.Path, rc.JSON) == nil
		}
		out = append(out, info)
	}
	return rc, out, nil
}

// validateBackupContent checks a backup file can be read and, when jsonFormat
// is set, parses as JSON.
func validateBackupContent(backupPath string, jsonFormat bool) error {
	content, err := os.ReadFile(backupPath)
	if err != nil {
		return fmt.Errorf("%w: cannot read backup: %v", ErrInvalidBackup, err)
	}
	if jsonFormat && !json.Valid(content) {
		return fmt.Errorf("%w: backup is not valid JSON: %s", ErrInvalidBackup, backupPath)
	}
	return nil
}

// isBackupOf reports whether backupPath names a backup produced for
// originalPath: a file directly inside <dir>/backup/ matching
// "<base>.bak-<timestamp>[-<seq>]<ext>". This keeps restore and delete from
// touching anything outside that backup directory.
func isBackupOf(originalPath, backupPath string) bool {
	if backupPath == "" {
		return false
	}
	backupDir := filepath.Join(filepath.Dir(originalPath), "backup")
	clean := filepath.Clean(backupPath)
	if filepath.Dir(clean) != backupDir {
		return false
	}
	base := filepath.Base(originalPath)
	ext := filepath.Ext(originalPath)
	name := filepath.Base(clean)
	prefix := base + ".bak-"
	if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ext) {
		return false
	}
	_, _, ok := parseBackupStamp(strings.TrimSuffix(strings.TrimPrefix(name, prefix), ext))
	return ok
}

// checkWritable verifies an existing file can be opened for writing before a
// restore overwrites it.
func checkWritable(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	return f.Close()
}

// RestoreConfigBackup restores the config file identified by configType from
// the given backupPath (one of the paths listed by ListConfigBackups).
func RestoreConfigBackup(configType, backupPath string) (*RestoreResult, error) {
	rc, ok := LookupRestorableConfig(configType)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownRestoreConfigType, configType)
	}
	realPath, err := rc.resolvePath()
	if err != nil {
		return nil, err
	}
	return RestoreBackup(realPath, backupPath, rc.JSON)
}

// RestoreBackup restores originalPath from a specific backup file. If the live
// config exists it is backed up first ("pre-restore" backup) so the restore is
// itself reversible. When validateJSON is set the backup must parse as JSON.
func RestoreBackup(originalPath, backupPath string, validateJSON bool) (*RestoreResult, error) {
	result := &RestoreResult{OriginalPath: originalPath, RestoredFrom: backupPath}

	if !isBackupOf(originalPath, backupPath) {
		result.Message = fmt.Sprintf("Not a backup of %s: %s", originalPath, backupPath)
		return result, fmt.Errorf("%w: %s is not a backup of %s", ErrInvalidBackup, backupPath, originalPath)
	}
	info, err := os.Stat(backupPath)
	if err != nil {
		if os.IsNotExist(err) {
			result.Message = fmt.Sprintf("Backup not found: %s", backupPath)
			return result, fmt.Errorf("%w: backup not found: %s", ErrInvalidBackup, backupPath)
		}
		result.Message = fmt.Sprintf("Failed to stat backup: %v", err)
		return result, err
	}
	if !info.Mode().IsRegular() {
		result.Message = fmt.Sprintf("Backup is not a regular file: %s", backupPath)
		return result, fmt.Errorf("%w: backup is not a regular file: %s", ErrInvalidBackup, backupPath)
	}

	// Read the backup before creating the pre-restore backup: that backup
	// rotates old ones, and the chosen backup may be one of them.
	content, err := os.ReadFile(backupPath)
	if err != nil {
		result.Message = fmt.Sprintf("Failed to read backup: %v", err)
		return result, err
	}
	if validateJSON && !json.Valid(content) {
		result.Message = fmt.Sprintf("Backup is not valid JSON: %s", backupPath)
		return result, fmt.Errorf("%w: backup is not valid JSON: %s", ErrInvalidBackup, backupPath)
	}

	if _, err := os.Stat(originalPath); err == nil {
		if err := checkWritable(originalPath); err != nil {
			result.Message = fmt.Sprintf("Current config is not writable: %v", err)
			return result, err
		}
		preBackup, err := backupFile(originalPath)
		if err != nil {
			result.Message = fmt.Sprintf("Failed to create pre-restore backup: %v", err)
			return result, err
		}
		result.PreRestoreBackup = preBackup
	} else if !os.IsNotExist(err) {
		result.Message = fmt.Sprintf("Failed to stat original file: %v", err)
		return result, err
	}

	if err := ensureDir(originalPath); err != nil {
		result.Message = fmt.Sprintf("Failed to ensure target directory: %v", err)
		return result, err
	}
	if _, err := writeManagedFileIfChanged(originalPath, content, 0644); err != nil {
		result.Message = fmt.Sprintf("Failed to restore from backup: %v", err)
		return result, err
	}

	result.Success = true
	if result.PreRestoreBackup != "" {
		result.Message = fmt.Sprintf("Restored %s from %s (pre-restore backup: %s)",
			originalPath, backupPath, result.PreRestoreBackup)
	} else {
		result.Message = fmt.Sprintf("Restored %s from %s", originalPath, backupPath)
	}
	return result, nil
}

// DeleteConfigBackup removes one backup file of configType. The path must be a
// backup of that config file (see isBackupOf).
func DeleteConfigBackup(configType, backupPath string) error {
	rc, ok := LookupRestorableConfig(configType)
	if !ok {
		return fmt.Errorf("%w: %s", ErrUnknownRestoreConfigType, configType)
	}
	realPath, err := rc.resolvePath()
	if err != nil {
		return err
	}
	if !isBackupOf(realPath, backupPath) {
		return fmt.Errorf("%w: %s is not a backup of %s", ErrInvalidBackup, backupPath, rc.DisplayPath)
	}
	if err := os.Remove(backupPath); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%w: backup not found: %s", ErrInvalidBackup, backupPath)
		}
		return err
	}
	return nil
}
