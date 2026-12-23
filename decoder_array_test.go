package msgpck

import (
	"errors"
	"math"
	"slices"
	"testing"
)

// numericArrayCase is a single-element array payload and the value each typed
// array decoder should produce for it.
type numericArrayCase[T any] struct {
	name string
	elem []byte
	want T
}

// runNumericArrayCases decodes each element wrapped in a one-element array.
func runNumericArrayCases[T comparable](t *testing.T, decode func(*Decoder) ([]T, error), cases []numericArrayCase[T]) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decode(NewDecoder(append([]byte{fixarrayPrefix | 1}, tc.elem...)))
			if err != nil {
				t.Fatalf(errMsgDecodeFailed, err)
			}
			if !slices.Equal(got, []T{tc.want}) {
				t.Errorf(errMsgGotWant, got, tc.want)
			}
		})
	}
}

func TestDecodeFloat64ArrayFormats(t *testing.T) {
	runNumericArrayCases(t, (*Decoder).DecodeFloat64Array, []numericArrayCase[float64]{
		{testPositiveFixint, []byte{42}, 42},
		{"negative fixint", []byte{0xe0}, -32},
		{"float32", []byte{formatFloat32, 0x3f, 0xc0, 0, 0}, 1.5},
		{"float64", []byte{formatFloat64, 0xc0, 0x04, 0, 0, 0, 0, 0, 0}, -2.5},
		{"uint8", []byte{formatUint8, 200}, 200},
		{"uint16", []byte{formatUint16, 0x9c, 0x40}, 40000},
		{"uint32", []byte{formatUint32, 0xff, 0xff, 0xff, 0xff}, math.MaxUint32},
		{"uint64", []byte{formatUint64, 0, 0, 0, 0, 0, 0, 0, 5}, 5},
		{"uint64 above int64 range", []byte{formatUint64, 0x80, 0, 0, 0, 0, 0, 0, 0}, 1 << 63},
		{"int8", []byte{formatInt8, 0x80}, math.MinInt8},
		{"int16", []byte{formatInt16, 0x80, 0}, math.MinInt16},
		{"int32", []byte{formatInt32, 0x80, 0, 0, 0}, math.MinInt32},
		{"int64", []byte{formatInt64, 0x80, 0, 0, 0, 0, 0, 0, 0}, math.MinInt64},
	})
}

func TestDecodeUint64ArrayFormats(t *testing.T) {
	runNumericArrayCases(t, (*Decoder).DecodeUint64Array, []numericArrayCase[uint64]{
		{testPositiveFixint, []byte{42}, 42},
		{"uint8", []byte{formatUint8, 200}, 200},
		{"uint16", []byte{formatUint16, 0x9c, 0x40}, 40000},
		{"uint32", []byte{formatUint32, 0xff, 0xff, 0xff, 0xff}, math.MaxUint32},
		{"uint64", []byte{formatUint64, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, math.MaxUint64},
	})
}

// testArrayDecodeErrors checks a typed array decoder against every truncation
// of a valid payload, wrong container and element types, and the length limit.
func testArrayDecodeErrors[T any](t *testing.T, name string, decode func(*Decoder) ([]T, error), valid []byte) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		if got, err := decode(NewDecoder(valid)); err != nil || len(got) != 2 {
			t.Fatalf("valid payload: got %v, err %v", got, err)
		}
		for n := range valid {
			if _, err := decode(NewDecoder(valid[:n])); !errors.Is(err, ErrUnexpectedEOF) {
				t.Errorf("truncated to %d bytes: "+errMsgUnexpectedEOF, n, err)
			}
		}
		if _, err := decode(NewDecoder([]byte{formatTrue})); !errors.Is(err, ErrTypeMismatch) {
			t.Errorf("wrong container: "+errMsgTypeMismatch, err)
		}
		if _, err := decode(NewDecoder([]byte{fixarrayPrefix | 1, formatTrue})); !errors.Is(err, ErrTypeMismatch) {
			t.Errorf("wrong element: "+errMsgTypeMismatch, err)
		}
		limited := NewDecoderWithConfig(valid, DefaultConfig().WithMaxArrayLen(1))
		if _, err := decode(limited); !errors.Is(err, ErrArrayTooLong) {
			t.Errorf(errMsgArrayTooLong, err)
		}
	})
}

func TestDecodeTypedArrayErrors(t *testing.T) {
	ints := []byte{formatArray16, 0, 2, 7, formatUint16, 1, 0}
	testArrayDecodeErrors(t, "int64", (*Decoder).DecodeInt64Array, ints)
	testArrayDecodeErrors(t, "uint64", (*Decoder).DecodeUint64Array, ints)
	testArrayDecodeErrors(t, "float64", (*Decoder).DecodeFloat64Array, ints)
	testArrayDecodeErrors(t, "string", (*Decoder).DecodeStringArray,
		[]byte{formatArray16, 0, 2, 0xa1, 'a', formatStr8, 1, 'b'})
}
