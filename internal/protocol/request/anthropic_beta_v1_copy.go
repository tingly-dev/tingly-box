package request

import (
	"math"
	"reflect"
	"strings"
	"sync"

	"github.com/anthropics/anthropic-sdk-go/packages/param"
)

// copyBetaToV1 is the fast path of ConvertAnthropicBetaToV1Request. The Beta
// and V1 param types share Go field names, JSON names and leaf types, so the
// downgrade can copy field by field instead of encoding the whole request to
// JSON and decoding it again (on a 1 MB request that round trip allocated
// ~22 MB, issue #2899). Strings are shared, not copied; structs and slices
// are rebuilt, and JSON leaves held in `any` (tool inputs, schemas) are
// shared as they are.
//
// It only takes requests whose wire form it reproduces exactly and reports
// false for anything else: param metadata (extra fields other than Omit,
// overrides, explicit null), a non-zero Beta field V1 has no place for, a
// union with more than one variant set, empty-but-not-nil slices and maps
// (the SDK's null sentinels look like that), non-JSON values in `any`, and
// NaN or infinite floats. The caller then takes the JSON round trip, which
// keeps those edge cases (and their errors) as they were.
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
	case reflect.String, reflect.Bool,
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
	return func(d, s reflect.Value) bool {
		var omitted map[string]any
		if meta >= 0 && !s.Field(meta).IsZero() {
			var ok bool
			if omitted, ok = omittedExtraFields(s); !ok {
				return false
			}
		}
		set := 0
		for _, fc := range fields {
			sv := s.Field(fc.src)
			if sv.IsZero() {
				continue
			}
			set++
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
		return !union || set <= 1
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
	var floats []int
	for i := range t.NumField() {
		switch t.Field(i).Type.Kind() {
		case reflect.Float32, reflect.Float64:
			floats = append(floats, i)
		}
	}
	return func(d, s reflect.Value) bool {
		for _, i := range floats {
			if f := s.Field(i).Float(); math.IsNaN(f) || math.IsInf(f, 0) {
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
// the struct; a key naming a modelled field would decode into that field.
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
			if known[iter.Key().String()] {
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
	case nil, string, bool:
		return true
	case float64:
		return !math.IsNaN(v) && !math.IsInf(v, 0)
	case map[string]any:
		for _, e := range v {
			if !isJSONValue(e) {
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
