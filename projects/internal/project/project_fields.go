package project

import (
	"fmt"
	"reflect"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// FieldKind says what happens to a db.Project field when a project is made
// from another one (Fork) or from the user's project defaults
// (.design/project-defaults.md). Every field of db.Project has one:
// TestEveryProjectFieldIsClassified fails on a new field until it is added to
// projectFields, so a new setting cannot be silently left out of either.
type FieldKind int

const (
	// FieldSetting is a plain setting that carries over to any project:
	// a fork copies it and the project defaults hold it.
	FieldSetting FieldKind = iota + 1
	// FieldGrant lets work happen without the user. The project defaults
	// hold it, because the user set it there on purpose; a fork does not
	// copy it, because it is granted per project.
	FieldGrant
	// FieldContent is about this project's own work (its goal, its
	// directories). A fork copies it; the defaults never hold it.
	FieldContent
	// FieldState is identity, bookkeeping or a legacy column: neither a fork
	// nor the defaults carry it.
	FieldState
)

// projectFields classifies every db.Project field by its Go name.
var projectFields = map[string]FieldKind{
	"ID":                         FieldState,
	"Type":                       FieldState,
	"Path":                       FieldState,
	"MainThreadID":               FieldState,
	"ThreadSeqWatermark":         FieldState,
	"Name":                       FieldState,
	"Goal":                       FieldContent,
	"Instructions":               FieldContent,
	"Repos":                      FieldContent,
	"PrimaryRepoPath":            FieldContent,
	"CoordinatorProfile":         FieldSetting,
	"ThreadProfile":              FieldSetting,
	"CoordinatorModel":           FieldSetting,
	"ThreadModel":                FieldSetting,
	"CoordinatorEffort":          FieldSetting,
	"CoordinatorPrompt":          FieldSetting,
	"OutputStyle":                FieldSetting,
	"OutputStyleText":            FieldSetting,
	"OutputStyleScope":           FieldSetting,
	"ThreadEffort":               FieldSetting,
	"CoordinatorAutoAnswer":      FieldSetting,
	"CoordinatorAutoAnswerSince": FieldState, // restamped when a project is made with auto-answer on
	"DecisionExpiryHours":        FieldSetting,
	"ThreadAutoAnswer":           FieldSetting,
	"AutoStartRequests":          FieldGrant,
	"SkillsRepoOff":              FieldSetting,
	"SkillsHomeOff":              FieldSetting,
	"PromptSuggestions":          FieldSetting,
	"ThreadPermissionMode":       FieldSetting,
	"ThreadSandbox":              FieldSetting,
	"ThreadMemoryBytes":          FieldSetting,
	"ThreadTasks":                FieldSetting,
	"ThreadCPU":                  FieldSetting,
	"ThreadGitHubAccess":         FieldState, // legacy, read once to migrate to GitHubAuto
	"GitHubAuto":                 FieldGrant,
	"NotifyPRConflicts":          FieldSetting,
	"DisableWorktree":            FieldContent, // goes with the directories
	"MaxRunningThreads":          FieldSetting,
	"Paused":                     FieldState,
	"Starred":                    FieldState,
	"ArchivedAt":                 FieldState,
	// The wide config (notification preferences and later settings) belongs to
	// the project it is set on. Whether a fork copies it, or the project
	// defaults carry it, is a later decision (.design/notification-settings.md);
	// until then it is neither copied nor a default.
	"ConfigJSON": FieldState,
	"Config":     FieldState,
	"DeletedAt":  FieldState,
	"CreatedAt":  FieldState,
	"UpdatedAt":  FieldState,
}

// ProjectFieldKind returns the kind of the db.Project field with Go name
// name, and false for a name that is not classified.
func ProjectFieldKind(name string) (FieldKind, bool) {
	k, ok := projectFields[name]
	return k, ok
}

// copyFields copies src's fields of the given kinds onto dst. Slices are
// copied, not shared, so changing one project's list never changes the
// other's.
func copyFields(dst, src *db.Project, kinds ...FieldKind) {
	d, s := reflect.ValueOf(dst).Elem(), reflect.ValueOf(src).Elem()
	t := d.Type()
	for i := 0; i < t.NumField(); i++ {
		kind, ok := projectFields[t.Field(i).Name]
		if !ok {
			panic(fmt.Sprintf("project: db.Project.%s is not classified in projectFields", t.Field(i).Name))
		}
		for _, k := range kinds {
			if k == kind {
				d.Field(i).Set(cloneValue(s.Field(i)))
				break
			}
		}
	}
}

// cloneValue is v, with a slice copied into a new backing array.
func cloneValue(v reflect.Value) reflect.Value {
	if v.Kind() != reflect.Slice || v.IsNil() {
		return v
	}
	c := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
	reflect.Copy(c, v)
	return c
}
