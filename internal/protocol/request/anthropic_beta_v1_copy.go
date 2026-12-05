package request

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/anthropics/anthropic-sdk-go/packages/param"
)

// copyBetaToV1 is the fast path of ConvertAnthropicBetaToV1Request. The old
// path encodes the Beta request and decodes it as V1; decoding maps each JSON
// key to the field of that name, and a union to the variant its "type" names.
// The copy follows the same map directly: Beta and V1 param types share
// field names, JSON names and leaf types, so it copies field by field instead
// (on a 1 MB request the round trip allocated ~30 MB, issue #2899). Strings
// are shared, not copied; structs and slices are rebuilt, and JSON leaves
// held in `any` (tool inputs, schemas) are shared as they are.
//
// Where the decoder does more than follow names, the copy defers to it. A
// union value whose variant is not fixed by its "type" is converted by its
// own JSON round trip (see buildUnionCopier). Anything else whose wire form
// the copy would not reproduce byte for byte makes it report false, and the
// caller takes the whole round trip, edge cases and errors included: param
// metadata (extra fields other than Omit, overrides, explicit null), a
// non-zero Beta field V1 has no place for, a union with more than one
// variant set, empty-but-not-nil slices and maps (the SDK's null sentinels
// look like that), non-JSON values in `any`, NaN or infinite floats, and
// strings that are not valid UTF-8 (the encoder writes a bad byte as \ufffd
// but a decoded U+FFFD as itself).
func copyBetaToV1(dst, src reflect.Value) bool {
	return copierFor(dst.Type(), src.Type())(dst, src)
}

type copier func(dst, src reflect.Value) bool

type copierKey struct{ dst, src reflect.Type }

var copiers sync.Map // copierKey -> copier

func copierFor(dst, src reflect.Type) copier {
	key := copierKey{dst, src}
	if c, ok := copiers.Load(key); ok {
		return c.(copier)
	}
	// Param types are recursive (tool results hold content blocks), so publish
	// an indirect copier before building, as encoding/json does.
	var (
		wg sync.WaitGroup
		f  copier
	)
	wg.Add(1)
	c, loaded := copiers.LoadOrStore(key, copier(func(d, s reflect.Value) bool {
		wg.Wait()
		return f(d, s)
	}))
	if loaded {
		return c.(copier)
	}
	f = buildCopier(dst, src)
	wg.Done()
	copiers.Store(key, f)
	return f
}

func refuse(reflect.Value, reflect.Value) bool { return false }

var (
	apiObjectType = reflect.TypeFor[param.APIObject]()
	apiUnionType  = reflect.TypeFor[param.APIUnion]()
	omitType      = reflect.TypeOf(param.Omit)
)

func buildCopier(dst, src reflect.Type) copier {
	switch src.Kind() {
	case reflect.String:
		if dst.Kind() != reflect.String {
			return refuse
		}
		return func(d, s reflect.Value) bool {
			if !utf8.ValidString(s.String()) {
				return false
			}
			d.SetString(s.String())
			return true
		}
	case reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if dst.Kind() != src.Kind() {
			return refuse
		}
		if dst == src {
			return func(d, s reflect.Value) bool { d.Set(s); return true }
		}
		return func(d, s reflect.Value) bool { d.Set(s.Convert(dst)); return true }
	case reflect.Float32, reflect.Float64:
		if dst.Kind() != src.Kind() {
			return refuse
		}
		return func(d, s reflect.Value) bool {
			if f := s.Float(); math.IsNaN(f) || math.IsInf(f, 0) {
				return false
			}
			d.SetFloat(s.Float())
			return true
		}
	case reflect.Interface:
		if dst != src {
			return refuse
		}
		return func(d, s reflect.Value) bool {
			if s.IsNil() {
				return true
			}
			if !isJSONValue(s.Interface()) {
				return false
			}
			d.Set(s)
			return true
		}
	case reflect.Pointer:
		if dst.Kind() != reflect.Pointer {
			return refuse
		}
		elem := copierFor(dst.Elem(), src.Elem())
		return func(d, s reflect.Value) bool {
			if s.IsNil() {
				return true
			}
			p := reflect.New(dst.Elem())
			if !elem(p.Elem(), s.Elem()) {
				return false
			}
			d.Set(p)
			return true
		}
	case reflect.Slice:
		if dst.Kind() != reflect.Slice {
			return refuse
		}
		elem := copierFor(dst.Elem(), src.Elem())
		return func(d, s reflect.Value) bool {
			if s.IsNil() {
				return true
			}
			n := s.Len()
			if n == 0 {
				return false
			}
			out := reflect.MakeSlice(dst, n, n)
			for i := range n {
				if !elem(out.Index(i), s.Index(i)) {
					return false
				}
			}
			d.Set(out)
			return true
		}
	case reflect.Map:
		if dst.Kind() != reflect.Map || src.Key().Kind() != reflect.String || dst.Key().Kind() != reflect.String {
			return refuse
		}
		elem := copierFor(dst.Elem(), src.Elem())
		return func(d, s reflect.Value) bool {
			if s.IsNil() {
				return true
			}
			if s.Len() == 0 {
				return false
			}
			out := reflect.MakeMapWithSize(dst, s.Len())
			v := reflect.New(dst.Elem()).Elem()
			for iter := s.MapRange(); iter.Next(); {
				if !utf8.ValidString(iter.Key().String()) {
					return false
				}
				v.SetZero()
				if !elem(v, iter.Value()) {
					return false
				}
				out.SetMapIndex(iter.Key().Convert(dst.Key()), v)
			}
			d.Set(out)
			return true
		}
	case reflect.Struct:
		if dst.Kind() != reflect.Struct {
			return refuse
		}
		return buildStructCopier(dst, src)
	}
	return refuse
}

// fieldCopy copies one Beta field into its V1 counterpart; dst < 0 means V1
// has no such field, so the Beta value must be zero.
type fieldCopy struct {
	src, dst int
	name     string
	copy     copier
	// tag reports the discriminator a union variant encodes, if it is fixed.
	tag func(reflect.Value) (string, bool)
}

func buildStructCopier(dst, src reflect.Type) copier {
	meta := -1
	union := false
	var fields []fieldCopy
	for i := range src.NumField() {
		sf := src.Field(i)
		if sf.Anonymous && (sf.Type == apiObjectType || sf.Type == apiUnionType) {
			meta, union = i, sf.Type == apiUnionType
			continue
		}
		if !sf.IsExported() {
			// A leaf shared by both packages, such as param.Opt[T].
			if dst == src {
				return leafStructCopier(src)
			}
			return refuse
		}
		name, inline := jsonFieldName(sf)
		if name == "-" {
			continue
		}
		fc := fieldCopy{src: i, dst: -1, name: name}
		if name == extraFieldsName {
			fc.copy = extraFieldsCopier(src)
		}
		if j := counterpartField(dst, sf, name, inline); j >= 0 {
			fc.dst = j
			if fc.copy == nil {
				fc.copy = copierFor(dst.Field(j).Type, sf.Type)
			}
		}
		fields = append(fields, fc)
	}
	if union {
		return buildUnionCopier(dst, src, fields, meta)
	}
	return func(d, s reflect.Value) bool {
		var omitted map[string]any
		if meta >= 0 && !s.Field(meta).IsZero() {
			var ok bool
			if omitted, ok = omittedExtraFields(s); !ok {
				return false
			}
		}
		for _, fc := range fields {
			sv := s.Field(fc.src)
			if sv.IsZero() {
				continue
			}
			if fc.dst < 0 {
				return false
			}
			if _, ok := omitted[fc.name]; ok {
				continue
			}
			if !fc.copy(d.Field(fc.dst), sv) {
				return false
			}
		}
		return true
	}
}

// buildUnionCopier copies a union variant to its V1 twin only when the V1
// decoder would pick that twin from the encoded variant alone: its "type"
// (or other `default:` tagged key) names exactly that twin. Without such a
// key the decoder scores every variant against the JSON, and V1 has fewer
// variants than Beta, so the round trip can land elsewhere (a Beta browser
// toolset with an unknown type comes back as bash_20250124). Such a value is
// converted by its own JSON round trip, which is the old path for just that
// value; the copy stays exact and only the union pays.
func buildUnionCopier(dst, src reflect.Type, fields []fieldCopy, meta int) copier {
	key, index := unionDiscriminator(dst)
	for k := range fields {
		if fields[k].dst >= 0 && key != "" {
			fields[k].tag = variantTag(src.Field(fields[k].src).Type, key)
		}
	}
	return func(d, s reflect.Value) bool {
		if meta >= 0 && !s.Field(meta).IsZero() {
			return false
		}
		var only *fieldCopy
		for k := range fields {
			if !s.Field(fields[k].src).IsZero() {
				if only != nil {
					return false
				}
				only = &fields[k]
			}
		}
		if only == nil {
			return true
		}
		sv := s.Field(only.src)
		if only.tag != nil {
			if tag, ok := only.tag(sv); ok {
				if j, ok := index[tag]; ok && j == only.dst {
					return only.copy(d.Field(only.dst), sv)
				}
			}
		}
		return roundTripValue(d, s)
	}
}

func roundTripValue(d, s reflect.Value) bool {
	raw, err := json.Marshal(s.Interface())
	if err != nil {
		return false
	}
	return json.Unmarshal(raw, d.Addr().Interface()) == nil
}

// unionDiscriminator mirrors how the SDK decoder picks a struct union
// variant (apijson deriveDiscriminator; registered unions key on the same
// "type" constants): the key whose `default:` values name the most variants
// uniquely, mapped to the field index of each.
func unionDiscriminator(t reflect.Type) (key string, index map[string]int) {
	byKey := map[string]map[string]int{}
	for j := range t.NumField() {
		f := t.Field(j)
		if !f.IsExported() {
			continue
		}
		vt := f.Type
		for vt.Kind() == reflect.Pointer {
			vt = vt.Elem()
		}
		if vt.Kind() != reflect.Struct {
			continue
		}
		for i := range vt.NumField() {
			vf := vt.Field(i)
			def, ok := vf.Tag.Lookup("default")
			if !ok {
				continue
			}
			name, inline := jsonFieldName(vf)
			if inline || name == "-" {
				continue
			}
			m := byKey[name]
			if m == nil {
				m = map[string]int{}
				byKey[name] = m
			}
			if _, dup := m[def]; dup {
				m[def] = -1
			} else {
				m[def] = j
			}
		}
	}
	for k, m := range byKey {
		usable := map[string]int{}
		for v, j := range m {
			if j >= 0 {
				usable[v] = j
			}
		}
		if len(usable) > len(index) || (len(usable) == len(index) && k < key) {
			key, index = k, usable
		}
	}
	return key, index
}

// variantTag returns how to read the discriminator a Beta union variant
// encodes under key, for a variant that is a pointer to a struct with a
// string field of that JSON name. A constant encodes its default when zero;
// any other empty value with omitzero is left out and fixes nothing.
func variantTag(t reflect.Type, key string) func(reflect.Value) (string, bool) {
	if t.Kind() != reflect.Pointer || t.Elem().Kind() != reflect.Struct {
		return nil
	}
	st := t.Elem()
	field := -1
	for i := range st.NumField() {
		if name, inline := jsonFieldName(st.Field(i)); !inline && name == key {
			field = i
		}
	}
	if field < 0 || st.Field(field).Type.Kind() != reflect.String {
		return nil
	}
	f := st.Field(field)
	def, constant := "", false
	if m, ok := f.Type.MethodByName("Default"); ok && m.Type.NumIn() == 1 && m.Type.NumOut() == 1 && m.Type.Out(0) == f.Type {
		def, constant = reflect.Zero(f.Type).Method(m.Index).Call(nil)[0].String(), true
	}
	omitzero := strings.Contains(f.Tag.Get("json"), ",omitzero")
	return func(v reflect.Value) (string, bool) {
		if tag := v.Elem().Field(field).String(); tag != "" {
			return tag, true
		}
		switch {
		case constant:
			return def, true
		case omitzero:
			return "", false
		}
		return "", true
	}
}

// counterpartField finds the V1 field for a Beta one: the same JSON name, or
// for a union variant (inline, no JSON name) the same Go name or else the one
// variant holding the V1 twin of its type (OfResultBlock
// []BetaWebSearchResultBlockParam is OfWebSearchToolResultBlockItem
// []WebSearchResultBlockParam). -1 if V1 has none.
func counterpartField(dst reflect.Type, sf reflect.StructField, name string, inline bool) int {
	twin, found := -1, 0
	for j := range dst.NumField() {
		df := dst.Field(j)
		if !df.IsExported() {
			continue
		}
		dname, dinline := jsonFieldName(df)
		if inline != dinline {
			continue
		}
		if !inline {
			if dname == name {
				return j
			}
			continue
		}
		if df.Name == sf.Name {
			return j
		}
		if isV1Twin(df.Type, sf.Type) {
			twin, found = j, found+1
		}
	}
	if found != 1 {
		return -1
	}
	return twin
}

func isV1Twin(v1, beta reflect.Type) bool {
	for v1.Kind() == beta.Kind() && (v1.Kind() == reflect.Pointer || v1.Kind() == reflect.Slice) {
		v1, beta = v1.Elem(), beta.Elem()
	}
	return v1.Kind() == reflect.Struct && beta.Kind() == reflect.Struct &&
		v1.PkgPath() == beta.PkgPath() && "Beta"+v1.Name() == beta.Name()
}

// omittedExtraFields accepts extra fields that only force keys out of the
// wire form (param.Omit, as the thinking budget removal sets). The JSON round
// trip leaves those fields zero and drops the extra fields; the caller
// restores the one it carries over.
func omittedExtraFields(s reflect.Value) (map[string]any, bool) {
	m, ok := s.Interface().(interface {
		ExtraFields() map[string]any
	})
	if !ok {
		return nil, false
	}
	extra := m.ExtraFields()
	if len(extra) == 0 {
		return nil, false // an override or an explicit null
	}
	for _, v := range extra {
		if reflect.TypeOf(v) != omitType || v != any(param.Omit) {
			return nil, false
		}
	}
	return extra, true
}

func leafStructCopier(t reflect.Type) copier {
	var floats, strs []int
	for i := range t.NumField() {
		switch t.Field(i).Type.Kind() {
		case reflect.Float32, reflect.Float64:
			floats = append(floats, i)
		case reflect.String:
			strs = append(strs, i)
		}
	}
	return func(d, s reflect.Value) bool {
		for _, i := range floats {
			if f := s.Field(i).Float(); math.IsNaN(f) || math.IsInf(f, 0) {
				return false
			}
		}
		for _, i := range strs {
			if !utf8.ValidString(s.Field(i).String()) {
				return false
			}
		}
		d.Set(s)
		return true
	}
}

// extraFieldsName stands in for the JSON name of an `api:"extrafields"` map
// (tool input schemas keep their unmodelled keys there).
const extraFieldsName = "\x00extrafields"

// extraFieldsCopier copies an extra-fields map whose keys are all unknown to
// the struct; a key naming a modelled field would decode into that field,
// and the SDK fails to encode an empty key.
func extraFieldsCopier(src reflect.Type) copier {
	known := map[string]bool{}
	for i := range src.NumField() {
		if name, inline := jsonFieldName(src.Field(i)); !inline {
			known[name] = true
		}
	}
	return func(d, s reflect.Value) bool {
		if s.Type() != d.Type() || s.Type().Key().Kind() != reflect.String {
			return false
		}
		for iter := s.MapRange(); iter.Next(); {
			if k := iter.Key().String(); k == "" || known[k] {
				return false
			}
		}
		return copierFor(d.Type(), s.Type())(d, s)
	}
}

func jsonFieldName(f reflect.StructField) (name string, inline bool) {
	if f.Tag.Get("api") == "extrafields" {
		return extraFieldsName, false
	}
	tag := f.Tag.Get("json")
	name, opts, _ := strings.Cut(tag, ",")
	for opt := range strings.SplitSeq(opts, ",") {
		if opt == "inline" {
			inline = true
		}
	}
	if name == "" && !inline {
		name = f.Name
	}
	return name, inline
}

// isJSONValue reports whether v is made only of the types encoding/json
// decodes into, so sharing it reproduces what the round trip would yield.
func isJSONValue(v any) bool {
	switch v := v.(type) {
	case nil, bool:
		return true
	case string:
		return utf8.ValidString(v)
	case float64:
		return !math.IsNaN(v) && !math.IsInf(v, 0)
	case map[string]any:
		for k, e := range v {
			if !utf8.ValidString(k) || !isJSONValue(e) {
				return false
			}
		}
		return true
	case []any:
		for _, e := range v {
			if !isJSONValue(e) {
				return false
			}
		}
		return true
	}
	return false
}
