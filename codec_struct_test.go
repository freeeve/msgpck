package msgpck

import (
	"bytes"
	"errors"
	"math"
	"reflect"
	"testing"
)

type (
	directID    int64
	directNames []string
)

// directFields has one field of every kind that is accessed directly, plus
// some that need reflection in between.
type directFields struct {
	Bool  bool              `msgpack:"bool"`
	Int   int               `msgpack:"int"`
	I8    int8              `msgpack:"i8"`
	I16   int16             `msgpack:"i16"`
	I32   int32             `msgpack:"i32"`
	I64   int64             `msgpack:"i64"`
	ID    directID          `msgpack:"id"`
	Arr   [2]int            `msgpack:"arr"`
	Uint  uint              `msgpack:"uint"`
	U8    uint8             `msgpack:"u8"`
	U16   uint16            `msgpack:"u16"`
	U32   uint32            `msgpack:"u32"`
	U64   uint64            `msgpack:"u64"`
	F32   float32           `msgpack:"f32"`
	F64   float64           `msgpack:"f64"`
	Str   string            `msgpack:"str"`
	Bytes []byte            `msgpack:"bytes"`
	Ptr   *int              `msgpack:"ptr"`
	Ints  []int             `msgpack:"ints"`
	I32s  []int32           `msgpack:"i32s"`
	I64s  []int64           `msgpack:"i64s"`
	U32s  []uint32          `msgpack:"u32s"`
	U64s  []uint64          `msgpack:"u64s"`
	F32s  []float32         `msgpack:"f32s"`
	F64s  []float64         `msgpack:"f64s"`
	Names directNames       `msgpack:"names"`
	MS    map[string]string `msgpack:"ms"`
	MA    map[string]any    `msgpack:"ma"`
}

func filledDirectFields() directFields {
	n := 7
	return directFields{
		Bool: true, Int: math.MinInt64, I8: math.MinInt8, I16: math.MinInt16, I32: math.MinInt32, I64: math.MaxInt64,
		ID: -5, Arr: [2]int{1, 2}, Uint: math.MaxUint64, U8: math.MaxUint8, U16: math.MaxUint16, U32: math.MaxUint32,
		U64: math.MaxUint64, F32: 1.5, F64: -2.25, Str: "text", Bytes: []byte{1, 2}, Ptr: &n,
		Ints: []int{1, -1}, I32s: []int32{2, -2}, I64s: []int64{3, -3}, U32s: []uint32{4}, U64s: []uint64{5},
		F32s: []float32{0.5}, F64s: []float64{0.25}, Names: directNames{"a", "b"},
		MS: map[string]string{"k": "v"}, MA: map[string]any{"k": "v"},
	}
}

func TestStructDirectRoundTrip(t *testing.T) {
	empty := directFields{
		Bytes: []byte{}, Ints: []int{}, I32s: []int32{}, I64s: []int64{}, U32s: []uint32{}, U64s: []uint64{},
		F32s: []float32{}, F64s: []float64{}, Names: directNames{}, MS: map[string]string{}, MA: map[string]any{},
	}
	for name, want := range map[string]directFields{"filled": filledDirectFields(), "zero": {}, "empty": empty} {
		t.Run(name, func(t *testing.T) {
			data, err := Marshal(&want)
			if err != nil {
				t.Fatalf(errMsgMarshalFailed, err)
			}
			byValue, err := Marshal(want)
			if err != nil || !bytes.Equal(data, byValue) {
				t.Errorf("Marshal by value differs from by pointer, err %v", err)
			}
			var got directFields
			if err := Unmarshal(data, &got); err != nil {
				t.Fatalf(errMsgUnmarshalFailed, err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf(errMsgGotWantStruct, got, want)
			}
		})
	}
}

// TestStructDirectNilClearsFields checks that nil values reset every field.
func TestStructDirectNilClearsFields(t *testing.T) {
	fields := codecFieldsOf(reflect.TypeFor[directFields]())
	e := NewEncoder(256)
	e.EncodeMapHeader(len(fields))
	for _, f := range fields {
		e.EncodeString(f.name)
		e.EncodeNil()
	}
	got := filledDirectFields()
	if err := Unmarshal(e.Bytes(), &got); err != nil {
		t.Fatalf(errMsgUnmarshalFailed, err)
	}
	if !reflect.DeepEqual(got, directFields{}) {
		t.Errorf("fields not cleared: %+v", got)
	}
}

// TestStructDirectErrors gives every field a value of the wrong type, an
// element of the wrong type, and truncated input.
func TestStructDirectErrors(t *testing.T) {
	for _, f := range codecFieldsOf(reflect.TypeFor[directFields]()) {
		header := append([]byte{fixmapPrefix | 1}, f.nameEncoded...)
		for _, value := range [][]byte{
			{invalidFormat}, {fixarrayPrefix | 1, invalidFormat}, {fixmapPrefix | 1, 0xa1, 'k', invalidFormat},
			{fixmapPrefix | 1, invalidFormat}, {}, {formatArray16, 0}, {formatMap16, 0}, {formatStr8, 9}, {formatUint16, 1},
		} {
			got := directFields{}
			if err := Unmarshal(append(bytes.Clone(header), value...), &got); err == nil {
				t.Errorf("field %s accepted % x: %+v", f.name, value, got)
			}
		}
	}

	limited := DefaultConfig().WithMaxArrayLen(1).WithMaxMapLen(1)
	var ints struct{ V []int }
	data := []byte{fixmapPrefix | 1, 0xa1, 'V', fixarrayPrefix | 2, 1, 2}
	if err := UnmarshalWithConfig(data, &ints, limited); !errors.Is(err, ErrArrayTooLong) {
		t.Errorf(errMsgArrayTooLong, err)
	}
	var strs struct{ V map[string]string }
	data = []byte{fixmapPrefix | 1, 0xa1, 'V', fixmapPrefix | 2, 0xa0, 0xa0, 0xa1, 'k', 0xa0}
	if err := UnmarshalWithConfig(data, &strs, limited); !errors.Is(err, ErrMapTooLong) {
		t.Errorf(errMsgMapTooLong, err)
	}
	for _, v := range []any{&ints, &strs} {
		data := []byte{fixmapPrefix | 1, 0xa1, 'V', fixarrayPrefix}
		if v == any(&strs) {
			data[3] = fixmapPrefix
		}
		if err := UnmarshalWithConfig(data, v, DefaultConfig().WithMaxDepth(1)); !errors.Is(err, ErrMaxDepthExceeded) {
			t.Errorf("expected ErrMaxDepthExceeded, got %v", err)
		}
	}
}

// TestFieldMatching checks both struct decoders with fields in any order,
// unknown fields, and names used by more than one field.
func TestFieldMatching(t *testing.T) {
	type target struct {
		A int `msgpack:"a"`
		B int `msgpack:"b"`
		X int `msgpack:"dup"`
		Y int `msgpack:"dup"`
		C int `msgpack:"c"`
	}
	tests := []struct {
		name string
		keys string // one letter per field; d is the duplicated name
		want target
	}{
		{"declaration order", "abdc", target{A: 1, B: 2, X: 3, C: 4}},
		{"reversed", "cdba", target{C: 1, X: 2, B: 3, A: 4}},
		{"unknown fields", "zazbzc", target{A: 2, B: 4, C: 6}},
		{"repeated keys keep the last value", "aab", target{A: 2, B: 3}},
		{"first field with a shared name wins", "ddc", target{X: 2, C: 3}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := NewEncoder(64)
			e.EncodeMapHeader(len(tc.keys))
			for i, key := range tc.keys {
				if key == 'd' {
					e.EncodeString("dup")
				} else {
					e.EncodeString(string(key))
				}
				e.EncodeInt(int64(i + 1))
			}
			var plain, cached target
			if err := Unmarshal(e.Bytes(), &plain); err != nil || plain != tc.want {
				t.Errorf("Unmarshal: got %+v, err %v, want %+v", plain, err, tc.want)
			}
			if err := GetStructDecoder[target](false).Decode(e.Bytes(), &cached); err != nil || cached != tc.want {
				t.Errorf("StructDecoder: got %+v, err %v, want %+v", cached, err, tc.want)
			}
		})
	}
}

// TestStructEncoderResultsAreIndependent checks that pooled buffers are not
// shared between results.
func TestStructEncoderResultsAreIndependent(t *testing.T) {
	enc := GetStructEncoder[singleField[string]]()
	first, err := enc.Encode(&singleField[string]{V: "first"})
	if err != nil {
		t.Fatalf(errMsgEncodeFailed, err)
	}
	want := bytes.Clone(first)
	if _, err := enc.Encode(&singleField[string]{V: "other"}); err != nil {
		t.Fatalf(errMsgEncodeFailed, err)
	}
	if !bytes.Equal(first, want) {
		t.Error("a later Encode changed an earlier result")
	}
}

// codecFieldsOf returns the fields the codec for struct type t encodes.
func codecFieldsOf(t reflect.Type) []codecField {
	b := codecBuilder{pending: map[reflect.Type]*typeCodec{}}
	var embedded []codecField
	return dedupeFields(b.collectFields(t, 0, 0, &embedded))
}
