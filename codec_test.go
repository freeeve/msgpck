package msgpck

import (
	"bytes"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

type (
	matrixID    int64
	matrixNames []string
	matrixBase  struct {
		BaseID   int    `msgpack:"base_id"`
		BaseName string `msgpack:"base_name"`
	}
	matrixItem struct {
		N int               `msgpack:"n"`
		T []string          `msgpack:"t,omitempty"`
		M map[string]string `msgpack:"m,omitempty"`
	}
)

// matrixTypes has a field of every supported shape. Every encoding and
// decoding entry point must treat it identically.
type matrixTypes struct {
	matrixBase
	Bool   bool                  `msgpack:"bool"`
	Int    int                   `msgpack:"int"`
	I8     int8                  `msgpack:"i8"`
	I16    int16                 `msgpack:"i16"`
	I32    int32                 `msgpack:"i32"`
	I64    int64                 `msgpack:"i64"`
	ID     matrixID              `msgpack:"id"`
	Uint   uint                  `msgpack:"uint"`
	U8     uint8                 `msgpack:"u8"`
	U16    uint16                `msgpack:"u16"`
	U32    uint32                `msgpack:"u32"`
	U64    uint64                `msgpack:"u64"`
	F32    float32               `msgpack:"f32"`
	F64    float64               `msgpack:"f64"`
	Str    string                `msgpack:"str"`
	Bytes  []byte                `msgpack:"bytes"`
	Time   time.Time             `msgpack:"time"`
	Ext    Ext                   `msgpack:"ext"`
	Any    any                   `msgpack:"any"`
	Ptr    *int                  `msgpack:"ptr"`
	PItem  *matrixItem           `msgpack:"pitem"`
	Item   matrixItem            `msgpack:"item"`
	Items  []matrixItem          `msgpack:"items"`
	PItems []*matrixItem         `msgpack:"pitems"`
	Arr    [2]int                `msgpack:"arr"`
	Ints   []int                 `msgpack:"ints"`
	I8s    []int8                `msgpack:"i8s"`
	U16s   []uint16              `msgpack:"u16s"`
	F32s   []float32             `msgpack:"f32s"`
	Bools  []bool                `msgpack:"bools"`
	Names  matrixNames           `msgpack:"names"`
	Nested [][]string            `msgpack:"nested"`
	Anys   []any                 `msgpack:"anys"`
	MS     map[string]string     `msgpack:"ms"`
	MI     map[string]int        `msgpack:"mi"`
	MA     map[string]any        `msgpack:"ma"`
	MK     map[int]string        `msgpack:"mk"`
	MItem  map[string]matrixItem `msgpack:"mitem"`
	OStr   string                `msgpack:"ostr,omitempty"`
	OInt   int                   `msgpack:"oint,omitempty"`
	OMap   map[string]int        `msgpack:"omap,omitempty"`
	OPtr   *int                  `msgpack:"optr,omitempty"`
	OSl    []int                 `msgpack:"osl,omitempty"`
	Skip   string                `msgpack:"-"`
	hidden int
}

func filledMatrix() matrixTypes {
	n := 7
	at := time.Unix(1700000000, 5).UTC()
	item := matrixItem{N: 1, T: []string{"a"}, M: map[string]string{"k": "v"}}
	return matrixTypes{
		matrixBase: matrixBase{BaseID: 9, BaseName: "base"},
		Bool:       true, Int: math.MinInt64, I8: math.MinInt8, I16: math.MaxInt16, I32: math.MinInt32, I64: math.MaxInt64,
		ID: -5, Uint: math.MaxUint64, U8: math.MaxUint8, U16: math.MaxUint16, U32: math.MaxUint32, U64: math.MaxUint64,
		F32: 1.5, F64: -2.25, Str: strings.Repeat("s", 40), Bytes: []byte{1, 2}, Time: at,
		Ext: Ext{Type: 7, Data: []byte{9}}, Any: map[string]any{"k": []any{int64(1), "x", at, Ext{Type: 3, Data: []byte{1, 2}}}},
		Ptr: &n, PItem: &item, Item: item, Items: []matrixItem{item, {N: 2}}, PItems: []*matrixItem{&item, nil},
		Arr: [2]int{1, 2}, Ints: []int{1, -1}, I8s: []int8{-8}, U16s: []uint16{16}, F32s: []float32{0.5},
		Bools: []bool{true, false}, Names: matrixNames{"a", "b"}, Nested: [][]string{{"a"}, nil, {}},
		Anys: []any{nil, true, 2.5, uint64(math.MaxUint64)}, MS: map[string]string{"k": "v"}, MI: map[string]int{"k": -1},
		MA: map[string]any{"k": "v"}, MK: map[int]string{-3: "v"}, MItem: map[string]matrixItem{"k": item},
		OStr: "o", OInt: 1, OMap: map[string]int{"k": 1}, OPtr: &n, OSl: []int{1},
	}
}

// encodeAll encodes v with every entry point and requires identical bytes.
func encodeAll[T any](t *testing.T, v *T) []byte {
	t.Helper()
	want, err := Marshal(v)
	if err != nil {
		t.Fatalf(errMsgMarshalFailed, err)
	}
	e := NewEncoder(16)
	withErr := GetStructEncoder[T]().EncodeWith(e, v)
	results := map[string]func() ([]byte, error){
		"Marshal by value": func() ([]byte, error) { return Marshal(*v) },
		"Encoder.Encode":   func() ([]byte, error) { e := NewEncoder(16); err := e.Encode(v); return e.Bytes(), err },
		"StructEncoder":    func() ([]byte, error) { return GetStructEncoder[T]().Encode(v) },
		"EncodeWith":       func() ([]byte, error) { return e.Bytes(), withErr },
	}
	for name, encode := range results {
		if got, err := encode(); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s differs from Marshal (err %v):\n got  % x\n want % x", name, err, got, want)
		}
	}
	return want
}

// decodeAll decodes data with every entry point, returning each result or error.
func decodeAll[T any](data []byte) map[string]func() (T, error) {
	into := func(decode func(*T) error) func() (T, error) {
		return func() (T, error) {
			var v T
			err := decode(&v)
			return v, err
		}
	}
	return map[string]func() (T, error){
		"Unmarshal":           into(func(v *T) error { return Unmarshal(data, v) }),
		"UnmarshalWithConfig": into(func(v *T) error { return UnmarshalWithConfig(data, v, Config{}) }),
		"DecodeStruct":        into(func(v *T) error { return NewDecoder(data).DecodeStruct(v) }),
		"StructDecoder":       into(func(v *T) error { return GetStructDecoder[T](false).Decode(data, v) }),
		"DecodeWith":          into(func(v *T) error { return GetStructDecoder[T](false).DecodeWith(NewDecoder(nil), data, v) }),
		"zero-copy":           into(func(v *T) error { return GetStructDecoder[T](true).Decode(data, v) }),
		"ZeroCopy()":          into(func(v *T) error { return GetStructDecoder[T](false).ZeroCopy().Decode(data, v) }),
	}
}

func TestCodecMatrixRoundTrip(t *testing.T) {
	empty := matrixTypes{
		Bytes: []byte{}, Items: []matrixItem{}, PItems: []*matrixItem{}, Ints: []int{}, I8s: []int8{}, U16s: []uint16{},
		F32s: []float32{}, Bools: []bool{}, Names: matrixNames{}, Nested: [][]string{}, Anys: []any{},
		MS: map[string]string{}, MI: map[string]int{}, MA: map[string]any{}, MK: map[int]string{},
		MItem: map[string]matrixItem{}, OMap: map[string]int{}, OSl: []int{}, Ext: Ext{Data: []byte{}},
	}
	zero := matrixTypes{Ext: Ext{Data: []byte{}}}
	// omitempty drops empty collections, so they decode as nil
	emptyWant := empty
	emptyWant.OMap, emptyWant.OSl = nil, nil

	for name, tc := range map[string]struct{ in, want matrixTypes }{
		"filled": {filledMatrix(), filledMatrix()}, "zero": {zero, zero}, "empty": {empty, emptyWant},
	} {
		t.Run(name, func(t *testing.T) {
			data := encodeAll(t, &tc.in)
			for entry, decode := range decodeAll[matrixTypes](data) {
				got, err := decode()
				if err != nil {
					t.Errorf("%s: %v", entry, err)
				} else if !reflect.DeepEqual(got, tc.want) {
					t.Errorf("%s:\n got  %+v\n want %+v", entry, got, tc.want)
				}
			}
		})
	}
}

// TestCodecMatrixOmitEmpty checks that omitted fields are really absent.
func TestCodecMatrixOmitEmpty(t *testing.T) {
	type omit struct {
		S string         `msgpack:"s,omitempty"`
		M map[string]int `msgpack:"m,omitempty"`
		P *int           `msgpack:"p,omitempty"`
		L []int          `msgpack:"l,omitempty"`
		A any            `msgpack:"a,omitempty"`
		B bool           `msgpack:"b,omitempty"`
		F float64        `msgpack:"f,omitempty"`
	}
	if data := encodeAll(t, &omit{M: map[string]int{}, L: []int{}}); !bytes.Equal(data, []byte{fixmapPrefix}) {
		t.Errorf("got % x, want an empty map", data)
	}
}

// TestCodecMatrixErrors feeds invalid values for one field to every decoding
// entry point and requires the same error from each.
func TestCodecMatrixErrors(t *testing.T) {
	maxU64 := []byte{formatUint64, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
	bigFloat := []byte{formatFloat64, 0x7e, 0x37, 0xe4, 0x3c, 0x88, 0x00, 0x75, 0x9c} // 1e300
	check := func(t *testing.T, name string, got map[string]func() (error, any), want error) {
		t.Helper()
		for entry, decode := range got {
			if err, v := decode(); !errors.Is(err, want) {
				t.Errorf("%s via %s: got %v (value %v), want %v", name, entry, err, v, want)
			}
		}
	}
	run := func(name string, want error, got map[string]func() (error, any)) {
		t.Run(name, func(t *testing.T) { check(t, name, got, want) })
	}
	run("300 into uint8", ErrOverflow, fieldErrors[uint8](formatUint16, 1, 44))
	run("-1 into uint", ErrOverflow, fieldErrors[uint](0xff))
	run("-100 into uint64", ErrOverflow, fieldErrors[uint64](formatInt8, 0x9c))
	run("200 into int8", ErrOverflow, fieldErrors[int8](formatUint8, 200))
	run("-129 into int8", ErrOverflow, fieldErrors[int8](formatInt16, 0xff, 0x7f))
	run("max uint64 into int64", ErrOverflow, fieldErrors[int64](maxU64...))
	run("max uint64 into int", ErrOverflow, fieldErrors[int](maxU64...))
	run("70000 into []uint16", ErrOverflow, fieldErrors[[]uint16](fixarrayPrefix|1, formatUint32, 0, 1, 0x11, 0x70))
	run("300 into map value", ErrOverflow, fieldErrors[map[string]int8](fixmapPrefix|1, 0xa1, 'k', formatUint16, 1, 44))
	run("1e300 into float32", ErrOverflow, fieldErrors[float32](bigFloat...))
	run("string into int", ErrTypeMismatch, fieldErrors[int](0xa1, 'x'))
	run("float into int", ErrTypeMismatch, fieldErrors[int](formatFloat32, 0, 0, 0, 0))
	run("int into string", ErrTypeMismatch, fieldErrors[string](1))
	run("int into bool", ErrTypeMismatch, fieldErrors[bool](1))
	run("map into slice", ErrTypeMismatch, fieldErrors[[]int](fixmapPrefix))
	run("array into map", ErrTypeMismatch, fieldErrors[map[string]int](fixarrayPrefix))
	run("int into time", ErrTypeMismatch, fieldErrors[time.Time](1))
	run("int into struct", ErrTypeMismatch, fieldErrors[matrixItem](1))
	run("truncated", ErrUnexpectedEOF, fieldErrors[[]string](fixarrayPrefix|2, 0xa1, 'x'))
}

// fieldErrors decodes raw as the only field of a struct through every
// decoding entry point, and as a bare value through Unmarshal.
func fieldErrors[F any](raw ...byte) map[string]func() (error, any) {
	out := map[string]func() (error, any){"bare Unmarshal": func() (error, any) {
		var v F
		return Unmarshal(raw, &v), v
	}}
	for entry, decode := range decodeAll[singleField[F]](fieldPayload(raw...)) {
		out[entry] = func() (error, any) {
			v, err := decode()
			return err, v.V
		}
	}
	return out
}

// TestCodecMatrixConversions checks lenient conversions that every entry
// point accepts: integers into floats, any integer format into any integer
// type that can hold the value, and nil into anything.
func TestCodecMatrixConversions(t *testing.T) {
	accept := func(t *testing.T, got map[string]func() (error, any), want any) {
		t.Helper()
		for entry, decode := range got {
			if err, v := decode(); err != nil || !reflect.DeepEqual(v, want) {
				t.Errorf("%s: got %#v (err %v), want %#v", entry, v, err, want)
			}
		}
	}
	t.Run("int into float64", func(t *testing.T) { accept(t, fieldErrors[float64](5), float64(5)) })
	t.Run("uint64 into float32", func(t *testing.T) {
		accept(t, fieldErrors[float32](formatUint64, 0, 0, 0, 0, 0, 0, 0, 5), float32(5))
	})
	t.Run("int into []float64", func(t *testing.T) { accept(t, fieldErrors[[]float64](fixarrayPrefix|1, 5), []float64{5}) })
	t.Run("int64 format into uint8", func(t *testing.T) {
		accept(t, fieldErrors[uint8](formatInt64, 0, 0, 0, 0, 0, 0, 0, 200), uint8(200))
	})
	t.Run("uint64 format into int8", func(t *testing.T) {
		accept(t, fieldErrors[int8](formatUint64, 0, 0, 0, 0, 0, 0, 0, 100), int8(100))
	})
	t.Run("str into bytes", func(t *testing.T) { accept(t, fieldErrors[[]byte](0xa1, 'x'), []byte("x")) })
	t.Run("nil into int", func(t *testing.T) { accept(t, fieldErrors[int](formatNil), 0) })
	t.Run("nil into slice", func(t *testing.T) { accept(t, fieldErrors[[]int](formatNil), []int(nil)) })
	t.Run("nil into struct", func(t *testing.T) { accept(t, fieldErrors[matrixItem](formatNil), matrixItem{}) })
	t.Run("nil into time", func(t *testing.T) { accept(t, fieldErrors[time.Time](formatNil), time.Time{}) })
	t.Run("array into fixed array", func(t *testing.T) {
		accept(t, fieldErrors[[2]int](fixarrayPrefix|3, 1, 2, 3), [2]int{1, 2})
	})
	t.Run("short array zeroes the rest", func(t *testing.T) {
		got := [3]int{7, 8, 9}
		if err := Unmarshal([]byte{fixarrayPrefix | 1, 1}, &got); err != nil || got != [3]int{1, 0, 0} {
			t.Errorf("got %v (err %v), want [1 0 0]", got, err)
		}
	})
}

// TestCodecMatrixAny checks the Go types chosen for untyped values.
func TestCodecMatrixAny(t *testing.T) {
	at := time.Unix(1700000000, 0).UTC()
	stamp := MarshalTimestamp(at)
	for name, tc := range map[string]struct {
		raw  []byte
		want any
	}{
		"small uint":        {[]byte{formatUint8, 200}, int64(200)},
		"uint64 in range":   {[]byte{formatUint64, 0, 0, 0, 0, 0, 0, 0, 5}, int64(5)},
		"uint64 over int64": {[]byte{formatUint64, 0x80, 0, 0, 0, 0, 0, 0, 0}, uint64(1 << 63)},
		"negative":          {[]byte{0xff}, int64(-1)},
		"float32":           {[]byte{formatFloat32, 0x3f, 0xc0, 0, 0}, float64(1.5)},
		"timestamp":         {stamp, at},
		"extension":         {[]byte{formatFixExt1, 7, 9}, Ext{Type: 7, Data: []byte{9}}},
		"binary":            {[]byte{formatBin8, 1, 9}, []byte{9}},
		"nested":            {[]byte{fixarrayPrefix | 1, fixmapPrefix | 1, 0xa1, 'k', 1}, []any{map[string]any{"k": int64(1)}}},
	} {
		t.Run(name, func(t *testing.T) {
			for entry, decode := range fieldErrors[any](tc.raw...) {
				if err, v := decode(); err != nil || !reflect.DeepEqual(v, tc.want) {
					t.Errorf("%s: got %#v (err %v), want %#v", entry, v, err, tc.want)
				}
			}
			if v, err := NewDecoder(tc.raw).DecodeAny(); err != nil || !reflect.DeepEqual(v, tc.want) {
				t.Errorf("DecodeAny: got %#v (err %v), want %#v", v, err, tc.want)
			}
			var inMap map[string]any
			if err := Unmarshal(append([]byte{fixmapPrefix | 1, 0xa1, 'k'}, tc.raw...), &inMap); err != nil || !reflect.DeepEqual(inMap["k"], tc.want) {
				t.Errorf("map value: got %#v (err %v), want %#v", inMap["k"], err, tc.want)
			}
		})
	}
}

// TestCodecEmbeddedStructs checks that embedded structs are flattened, that
// the nested form written by releases before v0.4.0 still decodes, and that
// the shallowest field wins when names collide.
func TestCodecEmbeddedStructs(t *testing.T) {
	type Inner struct {
		A    int `msgpack:"a"`
		Same int `msgpack:"same"`
	}
	type outer struct {
		Inner
		B    int `msgpack:"b"`
		Same int `msgpack:"same"`
	}
	in := outer{Inner: Inner{A: 1, Same: 2}, B: 3, Same: 4}
	data := encodeAll(t, &in)
	if want := []byte{fixmapPrefix | 3, 0xa1, 'a', 1, 0xa1, 'b', 3, 0xa4, 's', 'a', 'm', 'e', 4}; !bytes.Equal(data, want) {
		t.Errorf("got % x, want % x", data, want)
	}
	flatWant := outer{Inner: Inner{A: 1}, B: 3, Same: 4}
	legacy := []byte{fixmapPrefix | 2, 0xa5, 'I', 'n', 'n', 'e', 'r', fixmapPrefix | 2, 0xa1, 'a', 1, 0xa4, 's', 'a', 'm', 'e', 2, 0xa1, 'b', 3}
	legacyWant := outer{Inner: Inner{A: 1, Same: 2}, B: 3}
	for name, tc := range map[string]struct {
		data []byte
		want outer
	}{"flattened": {data, flatWant}, "legacy nested": {legacy, legacyWant}} {
		for entry, decode := range decodeAll[outer](tc.data) {
			if got, err := decode(); err != nil || got != tc.want {
				t.Errorf("%s via %s: got %+v (err %v), want %+v", name, entry, got, err, tc.want)
			}
		}
	}
}

// TestCodecGuards checks that misuse fails clearly instead of corrupting memory.
func TestCodecGuards(t *testing.T) {
	mustPanic := func(name string, f func()) {
		t.Helper()
		defer func() {
			if r, ok := recover().(string); !ok || !strings.Contains(r, "struct type") {
				t.Errorf("%s: got panic %v, want a message naming the struct requirement", name, r)
			}
		}()
		f()
	}
	mustPanic("decoder of pointer", func() { GetStructDecoder[*matrixItem](false) })
	mustPanic("decoder of int", func() { GetStructDecoder[int](true) })
	mustPanic("decoder of any", func() { GetStructDecoder[any](false) })
	mustPanic("encoder of slice", func() { GetStructEncoder[[]int]() })

	if _, err := GetStructEncoder[matrixItem]().Encode(nil); !errors.Is(err, ErrNilPointer) {
		t.Errorf("Encode(nil): got %v, want ErrNilPointer", err)
	}
	if err := GetStructEncoder[matrixItem]().EncodeWith(NewEncoder(8), nil); !errors.Is(err, ErrNilPointer) {
		t.Errorf("EncodeWith(nil): got %v, want ErrNilPointer", err)
	}
	if err := GetStructDecoder[matrixItem](false).Decode([]byte{fixmapPrefix}, nil); !errors.Is(err, ErrNilPointer) {
		t.Errorf("Decode(nil): got %v, want ErrNilPointer", err)
	}
	var nilPtr *matrixItem
	if err := Unmarshal([]byte{fixmapPrefix}, nilPtr); !errors.Is(err, ErrNotPointer) {
		t.Errorf("Unmarshal(nil pointer): got %v, want ErrNotPointer", err)
	}
	if _, err := Marshal(make(chan int)); !errors.Is(err, ErrUnsupportedType) {
		t.Errorf("Marshal(chan): got %v, want ErrUnsupportedType", err)
	}
}
