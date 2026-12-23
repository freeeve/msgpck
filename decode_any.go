package msgpck

import (
	"reflect"
	"sync"
	"unsafe"
)

// Decoder pool for zero-alloc Unmarshal
var decoderPool = sync.Pool{
	New: func() any { return &Decoder{cfg: DefaultConfig()} },
}

// DecodeAny decodes a MessagePack value directly into a Go native type:
// nil, bool, int64 (uint64 only for values above the int64 range), float64,
// string, []byte, []any, map[string]any, time.Time for timestamps and Ext for
// other extensions.
//
// WARNING: strings (including map keys), []byte values and extension data
// share memory with the input and change if it is modified or reused. Use
// Unmarshal for results that own their memory.
func (d *Decoder) DecodeAny() (any, error) {
	return decodeAnyValue(d, true)
}

// decodeInto decodes one value into the target v points to.
func (d *Decoder) decodeInto(v any) error {
	switch target := v.(type) {
	case *map[string]any:
		if target == nil {
			return ErrNotPointer
		}
		return decodeIntoMapStringAny(d, unsafe.Pointer(target))
	case *any:
		if target == nil {
			return ErrNotPointer
		}
		val, err := decodeAnyValue(d, d.zeroCopy)
		if err != nil {
			return err
		}
		*target = val
		return nil
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return ErrNotPointer
	}
	return codecFor(rv.Type().Elem()).dec(d, rv.UnsafePointer())
}

// Unmarshal decodes msgpack data into v, which must be a non-nil pointer.
//
// Supported targets are structs, maps, slices, arrays, pointers, strings,
// numbers, bools, []byte, time.Time (the timestamp extension), Ext and any,
// in any combination. Into any, values decode as described at
// [Decoder.DecodeAny].
//
// Struct fields are matched to map keys by the name in the `msgpack` tag, or
// the Go field name, exactly and case-sensitively. Unknown keys are skipped
// and fields missing from the input keep their values. Fields of embedded
// structs are matched as if they were declared in the outer struct.
//
// Numbers convert between formats when the value fits: any integer format
// decodes into any integer type that can hold the value, and integers decode
// into floats. A value that does not fit returns ErrOverflow. A nil in the
// input resets its target to the zero value. Maps are added to if the target
// already holds one.
//
// The result owns its memory, so data may be reused once Unmarshal returns.
// Bytes after the first value are ignored.
func Unmarshal(data []byte, v any) error {
	d := decoderPool.Get().(*Decoder)
	d.Reset(data)
	err := d.decodeInto(v)
	decoderPool.Put(d)
	return err
}

// UnmarshalWithConfig decodes msgpack data into v like [Unmarshal], with the
// limits in cfg. Limits left at zero use their defaults.
func UnmarshalWithConfig(data []byte, v any, cfg Config) error {
	d := NewDecoderWithConfig(data, cfg)
	return d.decodeInto(v)
}
