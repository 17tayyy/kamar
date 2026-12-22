// Package everyfield helps a test go through every field of a struct that is copied by hand, or that says how something
// runs, so that a field added to it and left out of a copy fails the test.
package everyfield

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"time"
)

// Changed is base with one of its fields changed at a time, by the field's name; those of a struct it embeds count as
// its own.
func Changed[T any](base T) map[string]T {
	out := map[string]T{}
	for _, f := range fields(reflect.TypeFor[T]()) {
		v := base
		change(reflect.ValueOf(&v).Elem().FieldByIndex(f.Index), 0)
		out[f.Name] = v
	}
	return out
}

// Full is a T with something in each of its fields, and in theirs.
func Full[T any]() T {
	var v T
	for _, f := range fields(reflect.TypeFor[T]()) {
		change(reflect.ValueOf(&v).Elem().FieldByIndex(f.Index), 0)
	}
	return v
}

// Empty are the fields of v, a struct or a pointer to one, that have nothing in them.
func Empty(v any) []string {
	s := reflect.Indirect(reflect.ValueOf(v))
	var out []string
	for _, f := range fields(s.Type()) {
		if s.FieldByIndex(f.Index).IsZero() {
			out = append(out, f.Name)
		}
	}
	return out
}

// Says is what each function v, a struct, has in its fields returns, by the field's name, but for those of skip and
// those it does not have.
func Says(v any, skip ...string) map[string][]any {
	s := reflect.ValueOf(v)
	out := map[string][]any{}
	for _, f := range fields(s.Type()) {
		fn := s.FieldByIndex(f.Index)
		if fn.Kind() != reflect.Func || fn.IsNil() || slices.Contains(skip, f.Name) {
			continue
		}
		var in []reflect.Value
		for i := range fn.Type().NumIn() {
			a := reflect.New(fn.Type().In(i)).Elem()
			if a.Type() == reflect.TypeFor[context.Context]() {
				a.Set(reflect.ValueOf(context.Background()))
			}
			in = append(in, a)
		}
		said := []any{}
		for _, r := range fn.Call(in) {
			said = append(said, r.Interface())
		}
		out[f.Name] = said
	}
	return out
}

// Answering is base with one of its functions at a time answering nothing, and then something in all it answers, by the
// field's name.
func Answering[T any](base T) map[string][2]T {
	out := map[string][2]T{}
	for _, f := range fields(reflect.TypeFor[T]()) {
		if f.Type.Kind() != reflect.Func {
			continue
		}
		var both [2]T
		for i := range both {
			both[i] = base
			reflect.ValueOf(&both[i]).Elem().FieldByIndex(f.Index).Set(reflect.MakeFunc(f.Type, func([]reflect.Value) []reflect.Value {
				var said []reflect.Value
				for r := range f.Type.NumOut() {
					v := reflect.New(f.Type.Out(r)).Elem()
					if i == 1 {
						change(v, 0)
					}
					said = append(said, v)
				}
				return said
			}))
		}
		out[f.Name] = both
	}
	return out
}

func fields(t reflect.Type) []reflect.StructField {
	return slices.DeleteFunc(reflect.VisibleFields(t), func(f reflect.StructField) bool { return f.Anonymous || !f.IsExported() })
}

// deepest is how far change goes into a type that holds itself.
const deepest = 6

func change(v reflect.Value, depth int) {
	if depth > deepest {
		return
	}
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(!v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(v.Int() + 7)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(v.Uint() + 7)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(v.Float() + 7)
	case reflect.String:
		v.SetString(v.String() + "x")
	case reflect.Pointer:
		p := reflect.New(v.Type().Elem())
		change(p.Elem(), depth+1)
		v.Set(p)
	case reflect.Slice:
		if v.Type() == reflect.TypeFor[json.RawMessage]() {
			v.SetBytes([]byte(`{"x":1}`))
			return
		}
		e := reflect.New(v.Type().Elem()).Elem()
		change(e, depth+1)
		v.Set(reflect.Append(v, e))
	case reflect.Map:
		k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		change(k, depth+1)
		change(e, depth+1)
		m := reflect.MakeMap(v.Type())
		m.SetMapIndex(k, e)
		v.Set(m)
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			v.Set(reflect.ValueOf(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))
			return
		}
		for _, f := range fields(v.Type()) {
			change(v.FieldByIndex(f.Index), depth+1)
		}
	default:
		panic(fmt.Sprintf("everyfield does not know how to change a %s", v.Type()))
	}
}
