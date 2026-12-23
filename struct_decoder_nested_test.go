package msgpck

import (
	"encoding/hex"
	"errors"
	"reflect"
	"testing"
)

type nestedRow struct {
	LibraryID        string  `msgpack:"l"`
	Owned            int32   `msgpack:"o"`
	Available        int32   `msgpack:"a"`
	Holds            int32   `msgpack:"h"`
	Wait             *int32  `msgpack:"w,omitempty"`
	AvailabilityType string  `msgpack:"t,omitempty"`
	FormatIDs        []int32 `msgpack:"f,omitempty"`
	UpdatedAt        int64   `msgpack:"u"`
}

type nestedPayload struct {
	Rows []nestedRow `msgpack:"r"`
}

type NestedBase struct {
	X int `msgpack:"x"`
}

type nestedEmbedded struct {
	NestedBase
	Y int `msgpack:"y"`
}

type nestedLeaf struct {
	S   string         `msgpack:"s"`
	Bo  bool           `msgpack:"bo"`
	I8  int8           `msgpack:"i8"`
	I16 int16          `msgpack:"i16"`
	U8  uint8          `msgpack:"u8"`
	U16 uint16         `msgpack:"u16"`
	U32 uint32         `msgpack:"u32"`
	P   *int32         `msgpack:"p"`
	L   []int32        `msgpack:"l"`
	M   map[string]int `msgpack:"m"`
	B   []byte         `msgpack:"b"`
	D   string         `msgpack:",omitempty"`
}

type nestedTree struct {
	V        int          `msgpack:"v"`
	Children []nestedTree `msgpack:"c"`
}

func ptrTo[T any](v T) *T { return &v }

// checkNestedRoundTrip marshals {"f": v} and requires both StructDecoder modes
// and Unmarshal to reproduce v.
func checkNestedRoundTrip[F any](t *testing.T, name string, v F) {
	t.Helper()
	type holder struct {
		F F `msgpack:"f"`
	}
	t.Run(name, func(t *testing.T) {
		want := holder{F: v}
		data, err := Marshal(want)
		if err != nil {
			t.Fatal(err)
		}
		decoders := map[string]func(*holder) error{
			"copy":      func(h *holder) error { return GetStructDecoder[holder](false).Decode(data, h) },
			"zeroCopy":  func(h *holder) error { return GetStructDecoder[holder](true).Decode(data, h) },
			"unmarshal": func(h *holder) error { return Unmarshal(data, h) },
		}
		for mode, decode := range decoders {
			var got holder
			if err := decode(&got); err != nil {
				t.Errorf("%s: %v", mode, err)
			} else if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: got %+v, want %+v", mode, got, want)
			}
		}
		// Every truncation must fail cleanly rather than panic or succeed.
		for n := range data {
			var got holder
			if err := GetStructDecoder[holder](false).Decode(data[:n], &got); err == nil {
				t.Errorf("truncated to %d bytes: expected error", n)
			}
		}
	})
}

// TestStructDecoderSliceOfStructs covers a []struct field silently decoding as empty (task 001).
func TestStructDecoderSliceOfStructs(t *testing.T) {
	data, err := hex.DecodeString("81a1729187a16ca862726f6f6b6c796ea16f01a16101a16802a174a66e6f726d616ca1669103a17564")
	if err != nil {
		t.Fatal(err)
	}
	want := nestedPayload{Rows: []nestedRow{{LibraryID: "brooklyn", Owned: 1, Available: 1, Holds: 2,
		AvailabilityType: "normal", FormatIDs: []int32{3}, UpdatedAt: 100}}}
	for _, zeroCopy := range []bool{false, true} {
		var got nestedPayload
		if err := GetStructDecoder[nestedPayload](zeroCopy).Decode(data, &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("zeroCopy=%v: got %+v, want %+v", zeroCopy, got, want)
		}
	}
}

func TestStructDecoderNestedShapes(t *testing.T) {
	leaf := nestedLeaf{S: "a", Bo: true, I8: -1, I16: -300, U8: 3, U16: 400, U32: 70000, P: ptrTo(int32(300)),
		L: []int32{1, 2}, M: map[string]int{"k": 1}, B: []byte("xy"), D: "default"}

	checkNestedRoundTrip(t, "struct", leaf)
	checkNestedRoundTrip(t, "slice of struct", []nestedLeaf{leaf, leaf})
	checkNestedRoundTrip(t, "empty slice of struct", []nestedLeaf{})
	checkNestedRoundTrip(t, "slice of pointer to struct", []*nestedLeaf{&leaf, nil})
	checkNestedRoundTrip(t, "row with pointer", []nestedRow{{Wait: ptrTo(int32(300))}, {UpdatedAt: 1}})
	checkNestedRoundTrip(t, "pointer to struct", &leaf)
	checkNestedRoundTrip(t, "pointer to pointer", ptrTo(ptrTo(int32(300))))
	checkNestedRoundTrip(t, "pointer to slice", &[]string{"a"})
	checkNestedRoundTrip(t, "embedded", nestedEmbedded{NestedBase{1}, 2})
	checkNestedRoundTrip(t, "slice of embedded", []nestedEmbedded{{NestedBase{1}, 2}})
	checkNestedRoundTrip(t, "map of struct", map[string]nestedLeaf{"a": leaf})
	checkNestedRoundTrip(t, "map of slice", map[string][]string{"a": {"b"}})
	checkNestedRoundTrip(t, "map of map", map[string]map[string]int{"a": {"b": 1}})
	checkNestedRoundTrip(t, "map of int8", map[string]int8{"a": -1})
	checkNestedRoundTrip(t, "map with int key", map[int]string{1: "x"})
	checkNestedRoundTrip(t, "slice of bool", []bool{true, false})
	checkNestedRoundTrip(t, "slice of slice", [][]int{{1}, {2, 3}})
	checkNestedRoundTrip(t, "slice of any", []any{"a", 1.5, nil})
	checkNestedRoundTrip(t, "slice of map", []map[string]int{{"a": 1}})
	checkNestedRoundTrip(t, "array", [2]int{1, 2})
	checkNestedRoundTrip(t, "any", any("x"))
	checkNestedRoundTrip(t, "tree", nestedTree{1, []nestedTree{{2, []nestedTree{}}}})
}

// TestStructDecoderNestedCopies verifies that non-zero-copy results survive reuse of the input buffer.
func TestStructDecoderNestedCopies(t *testing.T) {
	type holder struct {
		Rows []nestedLeaf      `msgpack:"r"`
		Any  []any             `msgpack:"a"`
		Map  map[string][]byte `msgpack:"m"`
	}
	want := holder{
		Rows: []nestedLeaf{{S: "abc", L: []int32{}, M: map[string]int{"key": 1}, B: []byte("bin")}},
		Any:  []any{"str", map[string]any{"k": "v"}},
		Map:  map[string][]byte{"key": []byte("val")},
	}
	data, err := Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var got holder
	if err := GetStructDecoder[holder](false).Decode(data, &got); err != nil {
		t.Fatal(err)
	}
	clear(data)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("result aliases the input buffer: got %+v, want %+v", got, want)
	}
}

func TestStructDecoderArrayLengthMismatch(t *testing.T) {
	type holder struct {
		F     [2]int `msgpack:"f"`
		After int    `msgpack:"after"`
	}
	data, err := Marshal(map[string]any{"f": []int{1, 2, 3}, "after": 9})
	if err != nil {
		t.Fatal(err)
	}
	var got holder
	if err := GetStructDecoder[holder](false).Decode(data, &got); err != nil {
		t.Fatal(err)
	}
	if want := (holder{[2]int{1, 2}, 9}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// checkNestedError requires decoding {"f": v} into a field of type F to fail with want.
func checkNestedError[F any](t *testing.T, name string, v any, want error) {
	t.Helper()
	type holder struct {
		F F `msgpack:"f"`
	}
	t.Run(name, func(t *testing.T) {
		data, err := Marshal(map[string]any{"f": v})
		if err != nil {
			t.Fatal(err)
		}
		var got holder
		if err := GetStructDecoder[holder](false).Decode(data, &got); !errors.Is(err, want) {
			t.Errorf("got error %v, want %v", err, want)
		}
	})
}

func TestStructDecoderNestedErrors(t *testing.T) {
	checkNestedError[[]nestedLeaf](t, "slice from string", "x", ErrTypeMismatch)
	checkNestedError[[2]int](t, "array from string", "x", ErrTypeMismatch)
	checkNestedError[map[int]string](t, "map from string", "x", ErrTypeMismatch)
	checkNestedError[nestedLeaf](t, "struct from string", "x", ErrTypeMismatch)
	checkNestedError[nestedLeaf](t, "nested bool from int", map[string]any{"bo": 1}, ErrTypeMismatch)
	checkNestedError[complex64](t, "complex", 1, ErrUnsupportedType)
	checkNestedError[error](t, "non-empty interface", "x", ErrUnsupportedType)
	checkNestedError[map[string]error](t, "map of non-empty interface", map[string]any{"a": "x"}, ErrUnsupportedType)
}

func TestStructDecoderUncomparableMapKey(t *testing.T) {
	type holder struct {
		F map[any]int `msgpack:"f"`
	}
	enc := NewEncoder(16)
	enc.EncodeMapHeader(1)
	enc.EncodeString("f")
	enc.EncodeMapHeader(1)
	enc.EncodeArrayHeader(0)
	enc.EncodeInt(1)
	var got holder
	if err := GetStructDecoder[holder](false).Decode(enc.Bytes(), &got); !errors.Is(err, ErrTypeMismatch) {
		t.Errorf("got error %v, want %v", err, ErrTypeMismatch)
	}
}

func TestStructDecoderNestedMaxDepth(t *testing.T) {
	enc := NewEncoder(1024)
	for i := 0; i < 200; i++ {
		enc.EncodeMapHeader(1)
		enc.EncodeString("c")
		enc.EncodeArrayHeader(1)
	}
	enc.EncodeMapHeader(0)

	cfg := DefaultConfig()
	cfg.MaxDepth = 50
	d := NewDecoderWithConfig(nil, cfg)
	var got nestedTree
	err := GetStructDecoder[nestedTree](false).DecodeWith(d, enc.Bytes(), &got)
	if !errors.Is(err, ErrMaxDepthExceeded) {
		t.Errorf("got error %v, want %v", err, ErrMaxDepthExceeded)
	}
}

func BenchmarkStructDecoderSliceOfStructs(b *testing.B) {
	rows := make([]nestedRow, 100)
	for i := range rows {
		rows[i] = nestedRow{LibraryID: "brooklyn", Owned: 1, AvailabilityType: "normal", FormatIDs: []int32{3}}
	}
	data, err := Marshal(nestedPayload{Rows: rows})
	if err != nil {
		b.Fatal(err)
	}
	dec := GetStructDecoder[nestedPayload](true)
	b.ReportAllocs()
	for b.Loop() {
		var got nestedPayload
		if err := dec.Decode(data, &got); err != nil {
			b.Fatal(err)
		}
	}
}
