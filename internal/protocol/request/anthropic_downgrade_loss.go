package request

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/shared/constant"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// The Beta -> V1 downgrade decodes the Beta wire JSON as V1. The V1 SDK does
// not fail on what it cannot represent; it loses it in three ways, all
// checked here so nothing nested in the request is dropped or remapped:
//
//   - a field V1 does not model is dropped (computer_20250124's display size);
//   - an array whose union holds a variant V1 lacks is dropped whole, valid
//     elements included (an assistant turn with an mcp_tool_use block reaches
//     the provider as {"role":"assistant"});
//   - a union variant V1 lacks is decoded as another variant that keeps the
//     wire type string (bash_20241022 is held as bash_20250124, mcp_toolset
//     gains the name "bash").

// downgradeLoss is one part of the Beta request the V1 request does not carry.
type downgradeLoss struct {
	path []string // JSON path segments, array indices in decimal
	// changed is the V1 value when V1 keeps the path but changes it; empty
	// when V1 drops it or decodes it as another variant.
	changed string
}

// checkDowngradeLoss returns an error naming the first part of beta (the Beta
// request's wire JSON) that v1Wire, the V1 request's wire JSON, or v1, the V1
// request itself, does not carry.
func checkDowngradeLoss(beta, v1Wire []byte, v1 *anthropic.MessageNewParams) error {
	// Both SDKs marshal shared fields in the same order, so a request V1
	// carries whole usually encodes to the same bytes.
	if !bytes.Equal(beta, v1Wire) {
		if loss := wireLoss(nil, gjson.ParseBytes(beta), gjson.ParseBytes(v1Wire)); loss != nil {
			return downgradeLossError(beta, narrowLoss(beta, *loss))
		}
	}
	if loss := remappedConstant(v1); loss != nil {
		return downgradeLossError(beta, *loss)
	}
	return nil
}

// wireLoss returns where b, the V1 wire, stops carrying a, the Beta wire.
// Fields V1 adds are not losses: they are defaults the SDK marshals.
func wireLoss(path []string, a, b gjson.Result) *downgradeLoss {
	switch {
	case a.IsObject():
		if !b.IsObject() {
			return lossAt(path, b)
		}
		kept := map[string]gjson.Result{}
		b.ForEach(func(key, value gjson.Result) bool {
			kept[key.String()] = value
			return true
		})
		var loss *downgradeLoss
		a.ForEach(func(key, value gjson.Result) bool {
			at := append(path[:len(path):len(path)], key.String())
			if other, ok := kept[key.String()]; ok {
				loss = wireLoss(at, value, other)
			} else {
				loss = lossAt(at, gjson.Result{})
			}
			return loss == nil
		})
		return loss
	case a.IsArray():
		if !b.IsArray() {
			return lossAt(path, b)
		}
		as, bs := a.Array(), b.Array()
		for i, value := range as {
			at := append(path[:len(path):len(path)], strconv.Itoa(i))
			if i >= len(bs) {
				return lossAt(path, gjson.Result{})
			}
			if loss := wireLoss(at, value, bs[i]); loss != nil {
				return loss
			}
		}
		if len(bs) != len(as) {
			return lossAt(path, b)
		}
		return nil
	}
	same := a.Type == b.Type
	switch a.Type {
	case gjson.Number:
		same = same && a.Num == b.Num
	case gjson.String:
		same = same && a.Str == b.Str
	}
	if !same {
		return lossAt(path, b)
	}
	return nil
}

func lossAt(path []string, v1 gjson.Result) *downgradeLoss {
	loss := &downgradeLoss{path: path}
	if v1.Exists() {
		loss.changed = v1.Raw
	}
	return loss
}

// narrowLoss points a lost array at the element responsible, by downgrading
// each element on its own; the SDK drops the whole array for one element it
// cannot decode, so the array alone does not say which block V1 lacks. It
// keeps the array when no single element is lost on its own, or when its
// elements are not typed blocks or tools.
func narrowLoss(beta []byte, loss downgradeLoss) downgradeLoss {
	array := gjson.GetBytes(beta, gjsonPath(loss.path))
	if !array.IsArray() || loss.changed != "" && !gjson.Parse(loss.changed).IsArray() {
		return loss
	}
	elements := array.Array()
	if len(elements) == 0 || !elements[0].Get("type").Exists() {
		return loss
	}
	if len(elements) == 1 {
		return downgradeLoss{path: append(loss.path[:len(loss.path):len(loss.path)], "0")}
	}
	for i, element := range elements {
		probe, err := sjson.SetRawBytes(append([]byte(nil), beta...), gjsonPath(loss.path), []byte("["+element.Raw+"]"))
		if err != nil {
			return loss
		}
		inner, ok := downgradeProbe(probe)
		if !ok || !hasPathPrefix(inner.path, loss.path) {
			continue
		}
		inner = narrowLoss(probe, inner)
		if len(inner.path) > len(loss.path) {
			inner.path[len(loss.path)] = strconv.Itoa(i)
		}
		return inner
	}
	return loss
}

// downgradeProbe decodes a Beta wire JSON as V1 and reports its first loss.
func downgradeProbe(beta []byte) (downgradeLoss, bool) {
	var v1 anthropic.MessageNewParams
	if err := json.Unmarshal(beta, &v1); err != nil {
		return downgradeLoss{}, false
	}
	v1Wire, err := json.Marshal(&v1)
	if err != nil {
		return downgradeLoss{}, false
	}
	loss := wireLoss(nil, gjson.ParseBytes(beta), gjson.ParseBytes(v1Wire))
	if loss == nil {
		return downgradeLoss{}, false
	}
	return *loss, true
}

var constantPackage = reflect.TypeFor[constant.Text]().PkgPath()

// remappedConstant finds a union variant V1 decoded from a Beta type it
// lacks: SDK constant fields (type discriminators, fixed tool names) hold
// their one value, so any other value means the variant was a guess. Values
// of type any are the client's own JSON and are not walked.
func remappedConstant(v1 *anthropic.MessageNewParams) *downgradeLoss {
	var path []string
	plan := constantPlanFor(reflect.TypeFor[anthropic.MessageNewParams]())
	if plan == nil || !plan.remapped(reflect.ValueOf(v1).Elem(), &path) || len(path) == 0 {
		return nil
	}
	// Point at the object holding the constant, whose type names it.
	return &downgradeLoss{path: path[:len(path)-1]}
}

// constantPlan says where in a type SDK constants sit, so the walk visits
// only those fields. It is built once per type; an empty plan visits nothing.
type constantPlan struct {
	constant string          // the constant's one value, for a constant type
	fields   []constantField // struct fields that can hold a constant
	elem     *constantPlan   // pointer, slice or array element
}

type constantField struct {
	index int
	name  string // JSON name; empty for an inline union variant
	plan  *constantPlan
}

// remapped reports whether v holds a constant with another value, leaving
// its JSON path in path.
func (p *constantPlan) remapped(v reflect.Value, path *[]string) bool {
	switch {
	case p.constant != "":
		return v.Len() > 0 && v.String() != p.constant
	case p.elem != nil && v.Kind() == reflect.Pointer:
		return !v.IsNil() && p.elem.remapped(v.Elem(), path)
	case p.elem != nil:
		for i := range v.Len() {
			*path = append(*path, strconv.Itoa(i))
			if p.elem.remapped(v.Index(i), path) {
				return true
			}
			*path = (*path)[:len(*path)-1]
		}
	default:
		for _, field := range p.fields {
			if field.name != "" {
				*path = append(*path, field.name)
			}
			if field.plan.remapped(v.Field(field.index), path) {
				return true
			}
			if field.name != "" {
				*path = (*path)[:len(*path)-1]
			}
		}
	}
	return false
}

var (
	constantPlans  sync.Map // reflect.Type -> *constantPlan, nil when it holds none
	constantPlanMu sync.Mutex
)

func constantPlanFor(t reflect.Type) *constantPlan {
	if plan, ok := constantPlans.Load(t); ok {
		return plan.(*constantPlan)
	}
	constantPlanMu.Lock()
	defer constantPlanMu.Unlock()
	return buildConstantPlan(t, map[reflect.Type]*constantPlan{})
}

// buildConstantPlan returns nil for a type that holds no constant. building
// holds the types being built, so a recursive type refers to its own plan.
func buildConstantPlan(t reflect.Type, building map[reflect.Type]*constantPlan) *constantPlan {
	if plan, ok := constantPlans.Load(t); ok {
		return plan.(*constantPlan)
	}
	if plan, ok := building[t]; ok {
		return plan
	}
	plan := &constantPlan{}
	building[t] = plan
	switch t.Kind() {
	case reflect.String:
		if t.PkgPath() == constantPackage {
			plan.constant = reflect.Zero(t).MethodByName("Default").Call(nil)[0].String()
		}
	case reflect.Pointer, reflect.Slice, reflect.Array:
		plan.elem = buildConstantPlan(t.Elem(), building)
	case reflect.Struct:
		for i := range t.NumField() {
			field := t.Field(i)
			tag, ok := field.Tag.Lookup("json")
			if !ok || !field.IsExported() || tag == "-" {
				continue
			}
			if inner := buildConstantPlan(field.Type, building); inner != nil {
				name, _, _ := strings.Cut(tag, ",")
				plan.fields = append(plan.fields, constantField{index: i, name: name, plan: inner})
			}
		}
	}
	delete(building, t)
	if plan.constant == "" && plan.elem == nil && len(plan.fields) == 0 {
		plan = nil
	}
	constantPlans.Store(t, plan)
	return plan
}

func downgradeLossError(beta []byte, loss downgradeLoss) error {
	at := formatPath(loss.path) + typeContext(beta, loss.path)
	if loss.changed != "" {
		return fmt.Errorf("downgrade Anthropic Beta request: %s changes to %s in V1", at, loss.changed)
	}
	return fmt.Errorf("downgrade Anthropic Beta request: %s has no V1 form", at)
}

// typeContext names the Beta type at path, or the type of the nearest
// object around it, so the error says which block or tool V1 lacks.
func typeContext(beta []byte, path []string) string {
	for end := len(path); end > 0; end-- {
		kind := gjson.GetBytes(beta, gjsonPath(path[:end])+".type")
		if kind.Type != gjson.String {
			continue
		}
		if end == len(path) {
			return fmt.Sprintf(" (type %q)", kind.Str)
		}
		return fmt.Sprintf(" (in %s, type %q)", formatPath(path[:end]), kind.Str)
	}
	return ""
}

func formatPath(path []string) string {
	var b strings.Builder
	for _, segment := range path {
		if _, err := strconv.Atoi(segment); err == nil {
			b.WriteString("[" + segment + "]")
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(segment)
	}
	return b.String()
}

func gjsonPath(path []string) string {
	escaped := make([]string, len(path))
	for i, segment := range path {
		escaped[i] = gjsonEscaper.Replace(segment)
	}
	return strings.Join(escaped, ".")
}

var gjsonEscaper = strings.NewReplacer(`\`, `\\`, ".", `\.`, "*", `\*`, "?", `\?`, "|", `\|`, "#", `\#`, "@", `\@`, "!", `\!`, "=", `\=`, "<", `\<`, ">", `\>`, "%", `\%`)

func hasPathPrefix(path, prefix []string) bool {
	if len(path) < len(prefix) {
		return false
	}
	for i := range prefix {
		if path[i] != prefix[i] {
			return false
		}
	}
	return true
}
