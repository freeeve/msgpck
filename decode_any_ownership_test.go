package msgpck

import (
	"reflect"
	"testing"
)

// ownershipTarget has a field for each way Unmarshal can produce strings or
// bytes, so all of them can be checked against reuse of the input buffer.
type ownershipTarget struct {
	S    string            `msgpack:"s"`
	B    []byte            `msgpack:"b"`
	A    any               `msgpack:"a"`
	E    any               `msgpack:"e"`
	List []any             `msgpack:"list"`
	M    map[string]any    `msgpack:"m"`
	MS   map[string]string `msgpack:"ms"`
}

// checkOwnsMemory decodes the same message twice, overwrites the input of the
// second, and requires both results to still match.
func checkOwnsMemory[T any](t *testing.T, name string, data []byte, decode func([]byte, *T) error) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		var want, got T
		if err := decode(append([]byte(nil), data...), &want); err != nil {
			t.Fatalf(errMsgDecodeFailed, err)
		}
		reused := append([]byte(nil), data...)
		if err := decode(reused, &got); err != nil {
			t.Fatalf(errMsgDecodeFailed, err)
		}
		for i := range reused {
			reused[i] = 'X'
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("result changed when the input buffer was reused:\ngot  %+v\nwant %+v", got, want)
		}
	})
}

func unmarshalInto[T any](data []byte, v *T) error { return Unmarshal(data, v) }

func TestUnmarshalOwnsMemory(t *testing.T) {
	nested := map[string]any{"key": "value", "list": []any{"item", []byte("bytes")}}
	e := NewEncoder(256)
	e.EncodeMapHeader(7)
	for _, kv := range []struct {
		key string
		val any
	}{
		{"s", "string"}, {"b", []byte("bytes")}, {"a", nested}, {"list", []any{"x", nested}},
		{"m", nested}, {"ms", map[string]string{"k1": "v1", "k2": "v2"}},
	} {
		e.EncodeString(kv.key)
		if err := e.Encode(kv.val); err != nil {
			t.Fatal(err)
		}
	}
	e.EncodeString("e")
	e.EncodeExt(7, []byte("ext data"))
	checkOwnsMemory(t, "struct", e.Bytes(), unmarshalInto[ownershipTarget])

	data, err := Marshal(nested)
	if err != nil {
		t.Fatal(err)
	}
	checkOwnsMemory(t, "map", data, unmarshalInto[map[string]any])
	checkOwnsMemory(t, "any", data, unmarshalInto[any])
	checkOwnsMemory(t, "cached struct decoder", fieldPayload(data...), GetStructDecoder[singleField[any]](false).Decode)

	type namedMap map[string]any
	checkOwnsMemory(t, "named map", data, unmarshalInto[namedMap])

	data, err = Marshal(map[string]string{"k1": "v1", "k2": "v2"})
	if err != nil {
		t.Fatal(err)
	}
	checkOwnsMemory(t, "string map", data, unmarshalInto[map[string]string])
}

// TestUnmarshalMapBehavior pins behavior shared by the direct and the
// reflective map decoders, using a named type to reach the latter.
func TestUnmarshalMapBehavior(t *testing.T) {
	type namedAny map[string]any
	type namedString map[string]string

	t.Run("merges into an existing map", func(t *testing.T) {
		data := []byte{fixmapPrefix | 2, 0xa1, 'a', formatNil, 0xa1, 'b', 0xa1, 'x'}
		direct, named := map[string]any{"a": 1, "z": true}, namedAny{"a": 1, "z": true}
		if err := Unmarshal(data, &direct); err != nil {
			t.Fatal(err)
		}
		if err := Unmarshal(data, &named); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"a": nil, "b": "x", "z": true}
		if !reflect.DeepEqual(direct, want) || !reflect.DeepEqual(map[string]any(named), want) {
			t.Errorf("got %v and %v, want %v", direct, named, want)
		}
	})

	t.Run("nil leaves the map unchanged", func(t *testing.T) {
		m := map[string]string{"a": "b"}
		if err := Unmarshal([]byte{formatNil}, &m); err != nil || len(m) != 1 {
			t.Errorf("got %v, err %v", m, err)
		}
	})

	t.Run("empty map is not nil", func(t *testing.T) {
		var m map[string]any
		var s map[string]string
		if Unmarshal([]byte{fixmapPrefix}, &m) != nil || Unmarshal([]byte{fixmapPrefix}, &s) != nil || m == nil || s == nil {
			t.Errorf("got %v and %v, want empty maps", m, s)
		}
	})

	t.Run("values do not leak between entries", func(t *testing.T) {
		type item struct{ A, B int }
		data := []byte{fixmapPrefix | 2, 0xa1, 'x', fixmapPrefix | 1, 0xa1, 'A', 1, 0xa1, 'y', fixmapPrefix | 1, 0xa1, 'B', 2}
		want := map[string]item{"x": {A: 1}, "y": {B: 2}}
		var top map[string]item
		var field singleField[map[string]item]
		if err := Unmarshal(data, &top); err != nil || !reflect.DeepEqual(top, want) {
			t.Errorf("top level: got %v, err %v", top, err)
		}
		if err := Unmarshal(fieldPayload(data...), &field); err != nil || !reflect.DeepEqual(field.V, want) {
			t.Errorf("struct field: got %v, err %v", field.V, err)
		}
	})

	t.Run("errors match", func(t *testing.T) {
		for _, data := range [][]byte{
			{formatTrue}, {fixmapPrefix | 1, 1, 1}, {fixmapPrefix | 1, 0xa1, 'k', invalidFormat},
			{fixmapPrefix | 1}, {fixmapPrefix | 1, 0xa1, 'k'}, {fixmapPrefix | 2, 0xa1, 'k', 0xa1, 'v'},
			{formatMap32, 0xff, 0xff, 0xff, 0xff}, {formatMap16, 0},
		} {
			var a map[string]any
			var na namedAny
			if e1, e2 := Unmarshal(data, &a), Unmarshal(data, &na); e1 == nil || e1 != e2 {
				t.Errorf("% x into map[string]any: direct %v, reflective %v", data, e1, e2)
			}
			var s map[string]string
			var ns namedString
			if e1, e2 := Unmarshal(data, &s), Unmarshal(data, &ns); e1 == nil || e1 != e2 {
				t.Errorf("% x into map[string]string: direct %v, reflective %v", data, e1, e2)
			}
		}
	})
}
