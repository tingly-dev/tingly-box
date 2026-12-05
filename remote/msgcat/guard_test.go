package msgcat

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// TestNoScatteredUserCopy is the guard that keeps user-visible copy in this
// catalog. It scans Remote and the Projects relay for the places that hand
// text to a user — SendText, prompt/notification/button literals, and the
// strings.Builder calls that assemble those prompts — and fails when one is
// built from a literal or fmt.Sprintf instead of msgcat.Text.
//
// imbot is a generic transport library: its own English runtime defaults are
// not product copy and are not scanned. Logs, audit fields, internal errors
// and the coordinator's model prompts are likewise not scanned.
func TestNoScatteredUserCopy(t *testing.T) {
	root := repoRoot(t)
	dirs := []string{
		filepath.Join(root, "remote"),
		filepath.Join(root, "projects", "internal", "project"),
	}
	// These files assemble a chat-facing message by hand; their WriteString
	// and Fprintf arguments are held to the same rule. Other Projects files
	// build prompts for the model, not for a person in a chat.
	builderFiles := map[string]bool{
		filepath.Join(root, "remote", "chat", "command_dispatch.go"):             true,
		filepath.Join(root, "remote", "chat", "project_route.go"):                true,
		filepath.Join(root, "remote", "ask", "tool_handlers.go"):                 true,
		filepath.Join(root, "projects", "internal", "project", "relay.go"):       true,
		filepath.Join(root, "projects", "internal", "project", "suggest_im.go"):  true,
		filepath.Join(root, "projects", "internal", "project", "chat_answer.go"): true,
		filepath.Join(root, "projects", "internal", "project", "decision.go"):    true,
		filepath.Join(root, "projects", "internal", "project", "threads.go"):     true,
	}
	var violations []string
	for _, dir := range dirs {
		scanGoFiles(t, dir, func(path string, f *ast.File, fset *token.FileSet) {
			inBuilder := builderFiles[path]
			ast.Inspect(f, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.CallExpr:
					if v := sinkLiteral(node, inBuilder); v != "" {
						violations = append(violations, location(root, path, fset, node.Pos())+": "+v)
					}
				case *ast.CompositeLit:
					if v := compositeLiteral(node); v != "" {
						violations = append(violations, location(root, path, fset, node.Pos())+": "+v)
					}
				}
				return true
			})
		}, false)
	}
	for _, v := range violations {
		t.Errorf("user-visible copy must come from msgcat: %s", v)
	}
}

func location(root, path string, fset *token.FileSet, pos token.Pos) string {
	p := fset.Position(pos)
	rel := path
	if r, err := filepath.Rel(root, path); err == nil {
		rel = r
	}
	return filepath.ToSlash(rel) + ":" + strconv.Itoa(p.Line)
}

// sinkLiteral reports a user-visible sink call whose text argument is built
// from a prose literal instead of the catalog.
func sinkLiteral(call *ast.CallExpr, inBuilder bool) string {
	name := calleeName(call.Fun)
	var positions []int
	switch name {
	case "SendText", "SendError", "Reply", "send", "sendCommandText", "sendCommandTextf":
		positions = allIndexes(len(call.Args))
	case "ActionButton":
		positions = []int{0}
	case "NewCommand":
		positions = []int{2} // (id, name, help)
	case "WriteString":
		if inBuilder {
			positions = []int{0}
		}
	case "Fprintf":
		if inBuilder && len(call.Args) > 1 && isFmt(call.Fun) {
			positions = []int{1}
		}
	}
	for _, i := range positions {
		if i >= len(call.Args) {
			continue
		}
		if isProse(call.Args[i]) {
			return name + " called with a literal at argument " + strconv.Itoa(i)
		}
	}
	return ""
}

// compositeLiteral reports a prompt/notification/button literal whose text
// field is built from a prose literal.
func compositeLiteral(lit *ast.CompositeLit) string {
	typ := typeName(lit.Type)
	fields := map[string]bool{
		"SendMessageOptions":   true,
		"RestateOptions":       true,
		"Prompt":               true,
		"Notification":         true,
		"Choice":               true,
		"Button":               true,
		"InlineKeyboardButton": true,
	}
	if !fields[typ] {
		return ""
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "Text", "Body", "Caption", "Title", "Label":
			if isProse(kv.Value) {
				return typ + "." + key.Name + " set from a literal"
			}
		}
	}
	return ""
}

func calleeName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

func typeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.SelectorExpr:
		return t.Sel.Name
	}
	return ""
}

func allIndexes(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

func isFmt(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == "fmt"
}

// isProse reports a string value a user would read: a non-empty string literal
// with at least one letter, a concatenation containing one, or a fmt.Sprintf
// whose format is prose. Symbol-only labels ("📁 ..", " · ") are allowed.
func isProse(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return false
		}
		s, err := strconv.Unquote(v.Value)
		if err != nil {
			s = strings.Trim(v.Value, "`\"")
		}
		return hasLetter(s)
	case *ast.BinaryExpr:
		return isProse(v.X) || isProse(v.Y)
	case *ast.CallExpr:
		if isFmt(v.Fun) {
			if sel, ok := v.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Sprintf" && len(v.Args) > 0 {
				return isProse(v.Args[0])
			}
		}
	}
	return false
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}
