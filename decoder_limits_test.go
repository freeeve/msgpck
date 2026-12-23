package msgpck

import (
	"bytes"
	"errors"
	"runtime"
	"testing"
)

// limitTarget decodes a raw value through one of the decoding entry points.
type limitTarget struct {
	name   string
	decode func(d *Decoder, raw []byte) error
}

// selfSlice is recursive, so its nesting is bounded only by the input.
type selfSlice []selfSlice

// limitTargets returns every path that decodes arbitrarily nested input.
func limitTargets() []limitTarget {
	return []limitTarget{
		{"Decode", func(d *Decoder, raw []byte) error {
			d.Reset(raw)
			_, err := d.Decode()
			return err
		}},
		{"DecodeAny", func(d *Decoder, raw []byte) error {
			d.Reset(raw)
			_, err := d.DecodeAny()
			return err
		}},
		{"StructDecoder any", func(d *Decoder, raw []byte) error {
			var out singleField[any]
			return GetStructDecoder[singleField[any]](false).DecodeWith(d, fieldPayload(raw...), &out)
		}},
		{"StructDecoder map any", func(d *Decoder, raw []byte) error {
			var out singleField[map[string]any]
			payload := append([]byte{fixmapPrefix | 1, 0xa1, 'k'}, raw...)
			return GetStructDecoder[singleField[map[string]any]](true).DecodeWith(d, fieldPayload(payload...), &out)
		}},
	}
}

// TestDecodeNestedLengthAmplification nests arrays that each claim nearly all
// of the remaining input. Every claim is plausible alone, but together they
// exceed what the message can hold, so little should be allocated.
func TestDecodeNestedLengthAmplification(t *testing.T) {
	const levels, claim = 1000, 20000
	raw := bytes.Repeat([]byte{formatArray16, claim >> 8, claim & 0xff}, levels)
	raw = append(raw, make([]byte, claim)...)

	for _, target := range limitTargets() {
		t.Run(target.name, func(t *testing.T) {
			d := NewDecoder(nil)
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			err := target.decode(d, raw)
			runtime.ReadMemStats(&after)
			if !errors.Is(err, ErrUnexpectedEOF) {
				t.Errorf(errMsgUnexpectedEOF, err)
			}
			if got := after.TotalAlloc - before.TotalAlloc; got > 20<<20 {
				t.Errorf("allocated %d bytes for a %d byte message", got, len(raw))
			}
		})
	}
}

// TestDecodeMaxDepth checks the depth limit for nested arrays and maps, and
// that input within the limit still decodes.
func TestDecodeMaxDepth(t *testing.T) {
	arrays := func(n int) []byte { return append(bytes.Repeat([]byte{fixarrayPrefix | 1}, n), 1) }
	maps := func(n int) []byte { return append(bytes.Repeat([]byte{fixmapPrefix | 1, 0xa1, 'k'}, n), 1) }

	for _, target := range limitTargets() {
		t.Run(target.name, func(t *testing.T) {
			d := NewDecoderWithConfig(nil, DefaultConfig().WithMaxDepth(20))
			for _, build := range []func(int) []byte{arrays, maps} {
				if err := target.decode(d, build(15)); err != nil {
					t.Errorf(errMsgUnexpectedErr, err)
				}
				if err := target.decode(d, build(25)); !errors.Is(err, ErrMaxDepthExceeded) {
					t.Errorf("expected ErrMaxDepthExceeded, got %v", err)
				}
			}
		})
	}

	t.Run("recursive slice type", func(t *testing.T) {
		raw := append(bytes.Repeat([]byte{fixarrayPrefix | 1}, 25), fixarrayPrefix)
		var out selfSlice
		if err := UnmarshalWithConfig(raw, &out, DefaultConfig().WithMaxDepth(20)); !errors.Is(err, ErrMaxDepthExceeded) {
			t.Errorf("expected ErrMaxDepthExceeded, got %v", err)
		}
		if err := Unmarshal(raw, &out); err != nil {
			t.Errorf(errMsgUnexpectedErr, err)
		}
	})
}

// TestDecodeDenseInput decodes messages made of one-byte elements, where the
// declared element count is as large as the input allows, and decodes several
// values from one Decoder to check the running count never rejects valid data.
func TestDecodeDenseInput(t *testing.T) {
	var one []byte
	for range 14 {
		one = append(one, fixarrayPrefix|2, fixarrayPrefix)
	}
	one = append(one, fixarrayPrefix|3, 1, fixmapPrefix|1, 0xa0, formatNil, formatTrue)

	for _, target := range limitTargets() {
		t.Run(target.name, func(t *testing.T) {
			d := NewDecoder(nil)
			for range 3 {
				if err := target.decode(d, one); err != nil {
					t.Fatalf(errMsgUnexpectedErr, err)
				}
			}
		})
	}

	t.Run("sequential values", func(t *testing.T) {
		const count = 50
		d := NewDecoder(bytes.Repeat(one, count))
		for i := range count {
			if _, err := d.DecodeAny(); err != nil {
				t.Fatalf("value %d: %v", i, err)
			}
		}
		if d.Remaining() != 0 {
			t.Errorf(errMsgGotLen, d.Remaining(), 0)
		}
	})
}
