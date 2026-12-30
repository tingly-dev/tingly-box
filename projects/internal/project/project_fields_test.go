package project

import (
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
)

// TestEveryProjectFieldIsClassified fails when db.Project gains a field that
// projectFields does not classify, or projectFields names one that is gone.
// Classify a new field there: a setting the user would want in every project
// (a model, a switch, a style) is FieldSetting.
func TestEveryProjectFieldIsClassified(t *testing.T) {
	typ := reflect.TypeOf(db.Project{})
	seen := map[string]bool{}
	for i := 0; i < typ.NumField(); i++ {
		name := typ.Field(i).Name
		seen[name] = true
		_, ok := projectFields[name]
		require.True(t, ok, "db.Project.%s is not classified in projectFields (project_fields.go)", name)
	}
	for name := range projectFields {
		require.True(t, seen[name], "projectFields names %s, which db.Project no longer has", name)
	}
}

// TestCopyFieldsDoesNotShareSlices: a list copied onto another project is its
// own, so editing one project's list never edits the other's.
func TestCopyFieldsDoesNotShareSlices(t *testing.T) {
	src := &db.Project{GitHubAuto: []string{links.GitHubPublish}, Repos: []db.Repo{{Path: "/a"}}}
	dst := &db.Project{}
	copyFields(dst, src, FieldGrant, FieldContent)
	dst.GitHubAuto[0] = links.GitHubMerge
	dst.Repos[0].Path = "/b"
	require.Equal(t, links.GitHubPublish, src.GitHubAuto[0])
	require.Equal(t, "/a", src.Repos[0].Path)
}

// filledProject is a project with every field but the store's own set to a
// non-zero value, so a test can see which of them a copy carried over.
func filledProject(t *testing.T) *db.Project {
	t.Helper()
	p := &db.Project{}
	v := reflect.ValueOf(p).Elem()
	typ := v.Type()
	for i := 0; i < typ.NumField(); i++ {
		f, name := v.Field(i), typ.Field(i).Name
		switch name {
		case "ID", "MainThreadID", "ThreadSeqWatermark", "CreatedAt", "UpdatedAt", "Path":
			continue // the store's, or a folder's
		case "Type":
			f.SetString(db.ProjectProject)
			continue
		}
		switch f.Kind() {
		case reflect.String:
			f.SetString("v-" + name)
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Int, reflect.Int64:
			f.SetInt(7)
		case reflect.Slice:
			switch f.Type().Elem().Kind() {
			case reflect.String:
				f.Set(reflect.ValueOf([]string{"v-" + name}))
			case reflect.Struct: // []db.Repo: the caller sets a real directory
			default:
				t.Fatalf("field %s: teach filledProject its type", name)
			}
		case reflect.Pointer:
			if f.Type().Elem() == reflect.TypeOf(db.ProjectConfig{}) {
				cfg := db.DefaultProjectConfig()
				f.Set(reflect.ValueOf(&cfg))
				continue
			}
			require.Equal(t, reflect.TypeOf(time.Time{}), f.Type().Elem(), "field %s: teach filledProject its type", name)
			now := time.Now()
			f.Set(reflect.ValueOf(&now))
		default:
			t.Fatalf("field %s: teach filledProject its kind %s", name, f.Kind())
		}
	}
	return p
}
