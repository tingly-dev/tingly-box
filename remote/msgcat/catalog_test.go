package msgcat

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// repoRoot is the repository root, found from this file's location
// (remote/msgcat/catalog_test.go).
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate catalog_test.go")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

// keyConstants parses keys.go and returns constant name → value.
func keyConstants(t *testing.T) map[string]Key {
	t.Helper()
	path := filepath.Join(repoRoot(t), "remote", "msgcat", "keys.go")
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parse keys.go: %v", err)
	}
	out := map[string]Key{}
	ast.Inspect(f, func(n ast.Node) bool {
		decl, ok := n.(*ast.GenDecl)
		if !ok || decl.Tok != token.CONST {
			return true
		}
		for _, spec := range decl.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				out[name.Name] = Key(strings.Trim(lit.Value, `"`))
			}
		}
		return true
	})
	if len(out) == 0 {
		t.Fatal("no key constants found in keys.go")
	}
	return out
}

// TestCatalogCoversKeys checks that every constant has a catalog entry and
// that the catalog has no entry without a constant.
func TestCatalogCoversKeys(t *testing.T) {
	consts := keyConstants(t)
	declared := map[Key]string{}
	for name, key := range consts {
		if prev, dup := declared[key]; dup {
			t.Errorf("key %q declared twice: %s and %s", key, prev, name)
		}
		declared[key] = name
		if _, ok := catalog[key]; !ok {
			t.Errorf("key %s (%q) has no catalog entry", name, key)
		}
	}
	for key := range catalog {
		if _, ok := declared[key]; !ok {
			t.Errorf("catalog key %q has no constant in keys.go", key)
		}
	}
}

// TestTranslationsComplete checks every key has non-empty text in all three
// languages and that placeholders agree across them.
func TestTranslationsComplete(t *testing.T) {
	for _, key := range Keys() {
		en, zh, ru, _ := Lookup(key)
		for lang, text := range map[Lang]string{EN: en, ZH: zh, RU: ru} {
			if strings.TrimSpace(text) == "" {
				t.Errorf("%q has no %s text", key, lang)
			}
		}
		want := verbs(en)
		for lang, text := range map[Lang]string{ZH: zh, RU: ru} {
			if got := verbs(text); strings.Join(got, ",") != strings.Join(want, ",") {
				t.Errorf("%q: %s placeholders %v differ from en %v", key, lang, got, want)
			}
		}
	}
}

// TestKeysAreUsed checks that every key constant is referenced by production
// code under remote/ or projects/. A key nobody uses is dead copy. imbot is
// a generic library and deliberately outside this catalog.
func TestKeysAreUsed(t *testing.T) {
	consts := keyConstants(t)
	used := map[string]bool{}
	root := repoRoot(t)
	for _, dir := range []string{"remote", "projects/internal/project"} {
		scanGoFiles(t, filepath.Join(root, dir), func(_ string, f *ast.File, _ *token.FileSet) {
			ast.Inspect(f, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				id, ok := sel.X.(*ast.Ident)
				if !ok || id.Name != "msgcat" {
					return true
				}
				used[sel.Sel.Name] = true
				return true
			})
		}, true)
	}
	var unused []string
	for name, key := range consts {
		if !used[name] {
			unused = append(unused, name+" ("+string(key)+")")
		}
	}
	sort.Strings(unused)
	for _, u := range unused {
		t.Errorf("unused catalog key: %s", u)
	}
}

// verbs returns the fmt verbs of a template in order, ignoring %%.
func verbs(s string) []string {
	var out []string
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			continue
		}
		if i+1 < len(s) && s[i+1] == '%' {
			i++
			continue
		}
		j := i + 1
		for j < len(s) {
			c := s[j]
			if c == '.' || (c >= '0' && c <= '9') || c == '-' || c == '+' || c == '#' || c == ' ' || c == '[' || c == ']' {
				j++
				continue
			}
			break
		}
		if j < len(s) {
			out = append(out, s[i:j+1])
			i = j
		}
	}
	return out
}

// scanGoFiles walks dir, parsing production (non-test) Go files and calling fn
// with each. includeTests keeps _test.go files too. Example programs are
// skipped: they demonstrate the library, they are not the product's copy.
func scanGoFiles(t *testing.T, dir string, fn func(path string, f *ast.File, fset *token.FileSet), includeTests bool) {
	t.Helper()
	fset := token.NewFileSet()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path == filepath.Join(repoRoot(t), "remote", "msgcat") {
				return filepath.SkipDir
			}
			if d.Name() == "node_modules" || d.Name() == "testdata" || d.Name() == "examples" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		if !includeTests && strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		fn(path, f, fset)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
}
