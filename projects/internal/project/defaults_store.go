package project

import (
	"encoding/json"
	"reflect"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// defaultsKey is the settings row holding the user's project defaults
// (.design/project-defaults.md).
const defaultsKey = "project_defaults"

// storedDefaults is that row: the fields that differ from the built-in
// values, by their JSON name. V is the format's version, for a later
// migration to read.
type storedDefaults struct {
	V      int                        `json:"v"`
	Values map[string]json.RawMessage `json:"values"`
}

// BuiltinDefaults is the project a new one starts from when the user has
// set no defaults: what Create has always given.
func BuiltinDefaults() *db.Project {
	return &db.Project{
		Type:                 db.ProjectProject,
		ThreadPermissionMode: DefaultPermissionMode,
		MaxRunningThreads:    db.DefaultMaxRunningThreads,
		GitHubAuto:           []string{},
	}
}

// IsDefaultsField reports whether the project defaults hold the db.Project
// field with Go name name: the settings and the grants.
func IsDefaultsField(name string) bool {
	k, ok := projectFields[name]
	return ok && (k == FieldSetting || k == FieldGrant)
}

// defaultsFields calls fn with each defaults field of p, its value and the
// key it is stored under.
func defaultsFields(p *db.Project, fn func(key string, v reflect.Value)) {
	v := reflect.ValueOf(p).Elem()
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		if IsDefaultsField(t.Field(i).Name) {
			fn(fieldKey(t.Field(i)), v.Field(i))
		}
	}
}

// fieldKey is a field's JSON name, or its Go name when it has none (a field
// served on its own route is tagged json:"-").
func fieldKey(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	if name == "" || name == "-" {
		return f.Name
	}
	return name
}

func (s *Service) loadDefaults() (storedDefaults, error) {
	var st storedDefaults
	if _, err := s.Store.GetSetting(defaultsKey, &st); err != nil {
		return storedDefaults{}, err
	}
	if st.Values == nil {
		st.Values = map[string]json.RawMessage{}
	}
	return st, nil
}

// Defaults is the project a new project starts from: the built-in values
// with the user's saved defaults over them. A saved value that no longer
// decodes is skipped (the built-in value stands) rather than failing.
func (s *Service) Defaults() (*db.Project, error) {
	st, err := s.loadDefaults()
	if err != nil {
		return nil, err
	}
	p := BuiltinDefaults()
	defaultsFields(p, func(key string, v reflect.Value) {
		raw, ok := st.Values[key]
		if !ok {
			return
		}
		val := reflect.New(v.Type())
		if err := json.Unmarshal(raw, val.Interface()); err != nil {
			logrus.WithError(err).WithField("field", key).Warn("project defaults: skipping a value that does not decode")
			return
		}
		v.Set(val.Elem())
	})
	if p.GitHubAuto == nil {
		p.GitHubAuto = []string{}
	}
	return p, nil
}

// SaveDefaults makes p's settings and grants the user's project defaults.
// Only values that differ from the built-in ones are stored, so a value the
// user never changed keeps following the built-in one; keys this version
// does not know (from a newer one) are kept.
func (s *Service) SaveDefaults(p *db.Project) error {
	st, err := s.loadDefaults()
	if err != nil {
		return err
	}
	builtin := map[string]reflect.Value{}
	defaultsFields(BuiltinDefaults(), func(key string, v reflect.Value) { builtin[key] = v })
	defaultsFields(p, func(key string, v reflect.Value) {
		delete(st.Values, key)
		if sameValue(v, builtin[key]) {
			return
		}
		b, err := json.Marshal(v.Interface())
		if err != nil {
			return // every defaults field is a plain value
		}
		st.Values[key] = b
	})
	st.V = 1
	return s.Store.PutSetting(defaultsKey, st)
}

// ResetDefaults forgets the user's project defaults: new projects start
// from the built-in values again.
func (s *Service) ResetDefaults() error {
	defer s.lockProject(defaultsLock)()
	return s.Store.DeleteSetting(defaultsKey)
}

// sameValue compares two field values, a nil and an empty list alike.
func sameValue(a, b reflect.Value) bool {
	if a.Kind() == reflect.Slice && a.Len() == 0 && b.Len() == 0 {
		return true
	}
	return reflect.DeepEqual(a.Interface(), b.Interface())
}

// fromDefaults is a new project's settings: a copy of the user's project
// defaults, taken once (a later change of the defaults does not reach it).
// A default that no longer works here, a profile that was removed or a
// sandbox this build does not have, falls back to the built-in value, and a
// coordinator auto-answer that is on counts from now, as if turned on at
// creation.
func (s *Service) fromDefaults() *db.Project {
	d, err := s.Defaults()
	if err != nil {
		logrus.WithError(err).Warn("project defaults: unreadable, a new project starts from the built-in values")
		d = BuiltinDefaults()
	}
	p := &db.Project{}
	copyFields(p, d, FieldSetting, FieldGrant)
	// The defaults carry the notification switches, not the one grant in the
	// config (project_files, reading a project's directories from the web).
	p.ConfigJSON = db.ConfigWithoutGrants(p.ConfigJSON)
	if s.Threads != nil {
		for _, profile := range []*string{&p.CoordinatorProfile, &p.ThreadProfile} {
			if !s.Threads.Launchable(*profile) {
				logrus.WithField("profile", *profile).Warn("project defaults: profile unavailable, a new project uses the connection default")
				*profile = ""
			}
		}
	}
	if !ValidSandbox(p.ThreadSandbox) {
		logrus.WithField("sandbox", p.ThreadSandbox).Warn("project defaults: unknown sandbox, a new project runs threads on the host")
		p.ThreadSandbox = ""
	}
	if p.CoordinatorAutoAnswer != "" {
		setting := p.CoordinatorAutoAnswer
		p.CoordinatorAutoAnswer = ""
		SetCoordinatorAutoAnswer(p, setting, time.Now())
	}
	return p
}
