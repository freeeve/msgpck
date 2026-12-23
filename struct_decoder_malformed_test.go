package msgpck

import (
	"errors"
	"testing"
)

// singleField wraps a field type so each typed field decoder can be driven
// through the public struct decoder.
type singleField[F any] struct {
	V F `msgpack:"v"`
}

// fieldPayload returns a one-field map message whose "v" value is raw.
func fieldPayload(raw ...byte) []byte {
	return append([]byte{fixmapPrefix | 1, 0xa1, 'v'}, raw...)
}

// testMalformedField encodes a valid two-element container, then checks that
// every truncation, a wrong container type, an invalid element, and a
// container over the configured limit are all rejected.
func testMalformedField[F any](t *testing.T, name string, valid F, badElem []byte, limit Config, limitErr error) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		data, err := GetStructEncoder[singleField[F]]().Encode(&singleField[F]{V: valid})
		if err != nil {
			t.Fatalf(errMsgEncodeFailed, err)
		}
		for _, zeroCopy := range []bool{false, true} {
			dec := GetStructDecoder[singleField[F]](zeroCopy)
			var out singleField[F]
			if err := dec.Decode(data, &out); err != nil {
				t.Fatalf(errMsgDecodeFailedCap, err)
			}
			for n := range data {
				if err := dec.Decode(data[:n], &out); !errors.Is(err, ErrUnexpectedEOF) {
					t.Errorf("truncated to %d of %d bytes: "+errMsgUnexpectedEOF, n, len(data), err)
				}
			}
			if err := dec.Decode(fieldPayload(formatTrue), &out); !errors.Is(err, ErrTypeMismatch) {
				t.Errorf("wrong container: "+errMsgTypeMismatch, err)
			}
			err := dec.Decode(fieldPayload(badElem...), &out)
			if !errors.Is(err, ErrTypeMismatch) && !errors.Is(err, ErrInvalidFormat) {
				t.Errorf("invalid element: "+errMsgTypeMismatch, err)
			}
			if err := dec.DecodeWith(NewDecoderWithConfig(nil, limit), data, &out); !errors.Is(err, limitErr) {
				t.Errorf("over limit: got %v, want %v", err, limitErr)
			}
		}
	})
}

// invalidFormat is the one format byte msgpack reserves as never used.
const invalidFormat = 0xc1

func testMalformedSlice[E any](t *testing.T, name string, a, b E) {
	t.Helper()
	testMalformedField(t, name, []E{a, b}, []byte{fixarrayPrefix | 1, invalidFormat},
		DefaultConfig().WithMaxArrayLen(1), ErrArrayTooLong)
}

func testMalformedMap[E any](t *testing.T, name string, a, b E) {
	t.Helper()
	testMalformedField(t, name, map[string]E{"a": a, "b": b}, []byte{fixmapPrefix | 1, 0xa1, 'k', invalidFormat},
		DefaultConfig().WithMaxMapLen(1), ErrMapTooLong)
}

func TestStructDecoderMalformedSlices(t *testing.T) {
	testMalformedSlice(t, "string", "x", "yz")
	testMalformedSlice[int](t, "int", 1, -1000)
	testMalformedSlice[int64](t, "int64", 1, -1000)
	testMalformedSlice[int32](t, "int32", 1, -1000)
	testMalformedSlice[int16](t, "int16", 1, -1000)
	testMalformedSlice[int8](t, "int8", 1, -100)
	testMalformedSlice[uint](t, "uint", 1, 1000)
	testMalformedSlice[uint64](t, "uint64", 1, 1000)
	testMalformedSlice[uint32](t, "uint32", 1, 1000)
	testMalformedSlice[uint16](t, "uint16", 1, 1000)
	testMalformedSlice[float64](t, "float64", 1.5, 2.5)
	testMalformedSlice[float32](t, "float32", 1.5, 2.5)
}

func TestStructDecoderMalformedMaps(t *testing.T) {
	testMalformedMap(t, "string", "x", "yz")
	testMalformedMap[int](t, "int", 1, -1000)
	testMalformedMap[int64](t, "int64", 1, -1000)
	testMalformedMap[int32](t, "int32", 1, -1000)
	testMalformedMap[uint64](t, "uint64", 1, 1000)
	testMalformedMap[uint32](t, "uint32", 1, 1000)
	testMalformedMap[float64](t, "float64", 1.5, 2.5)
	testMalformedMap(t, "bool", true, false)
	testMalformedMap[any](t, "any", "x", int64(1000))
}

// testUint64IntoFloat decodes raw into F with both the cached struct decoder
// and Unmarshal, which use separate float conversions.
func testUint64IntoFloat[F any](t *testing.T, name string, raw []byte, check func(F) bool) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		data := fieldPayload(raw...)
		var cached, reflected singleField[F]
		if err := GetStructDecoder[singleField[F]](false).Decode(data, &cached); err != nil {
			t.Errorf("StructDecoder: "+errMsgDecodeFailed, err)
		} else if !check(cached.V) {
			t.Errorf("StructDecoder: got %v", cached.V)
		}
		if err := Unmarshal(data, &reflected); err != nil {
			t.Errorf(errMsgUnmarshalFailed, err)
		} else if !check(reflected.V) {
			t.Errorf("Unmarshal: got %v", reflected.V)
		}
	})
}

func TestStructDecoderFloatFromUint64(t *testing.T) {
	const want = 1 << 63
	num := []byte{formatUint64, 0x80, 0, 0, 0, 0, 0, 0, 0}
	arr := append([]byte{fixarrayPrefix | 1}, num...)
	obj := append([]byte{fixmapPrefix | 1, 0xa1, 'k'}, num...)

	testUint64IntoFloat(t, "float64", num, func(v float64) bool { return v == want })
	testUint64IntoFloat(t, "float32", num, func(v float32) bool { return v == want })
	testUint64IntoFloat(t, "float64 pointer", num, func(v *float64) bool { return v != nil && *v == want })
	testUint64IntoFloat(t, "float64 slice", arr, func(v []float64) bool { return len(v) == 1 && v[0] == want })
	testUint64IntoFloat(t, "float32 slice", arr, func(v []float32) bool { return len(v) == 1 && v[0] == want })
	testUint64IntoFloat(t, "float64 map", obj, func(v map[string]float64) bool { return v["k"] == want })
}
