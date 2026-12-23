package msgpck

import (
	"reflect"
	"sync"
	"time"
)

// Encode encodes any Go value to msgpack.
//
// Structs are written as maps keyed by the name in the `msgpack` tag, or the
// Go field name. A tag of "-" skips the field and ",omitempty" skips it when
// it is false, zero, nil or an empty string, slice or map. Fields of embedded
// structs are written as if they were declared in the outer struct. time.Time
// is written as the timestamp extension, Ext as extension data, []byte as
// binary, and nil slices, maps and pointers as nil.
func (e *Encoder) Encode(v any) error {
	// Fast paths for common types to avoid reflection
	switch val := v.(type) {
	case nil:
		e.EncodeNil()
		return nil
	case bool:
		e.EncodeBool(val)
		return nil
	case int:
		e.EncodeInt(int64(val))
		return nil
	case int64:
		e.EncodeInt(val)
		return nil
	case int32:
		e.EncodeInt(int64(val))
		return nil
	case uint:
		e.EncodeUint(uint64(val))
		return nil
	case uint64:
		e.EncodeUint(val)
		return nil
	case uint32:
		e.EncodeUint(uint64(val))
		return nil
	case float64:
		e.EncodeFloat64(val)
		return nil
	case float32:
		e.EncodeFloat32(val)
		return nil
	case string:
		e.EncodeString(val)
		return nil
	case []byte:
		e.EncodeBinary(val)
		return nil
	case map[string]any:
		return e.encodeMapStringAny(val)
	case []any:
		return e.encodeSliceAny(val)
	case time.Time:
		e.EncodeTimestamp(val)
		return nil
	}
	return e.encodeReflect(v)
}

// encodeMapStringAny is a fast path for map[string]any
func (e *Encoder) encodeMapStringAny(m map[string]any) error {
	if m == nil {
		e.EncodeNil()
		return nil
	}
	e.EncodeMapHeader(len(m))
	for k, v := range m {
		e.EncodeString(k)
		if err := e.Encode(v); err != nil {
			return err
		}
	}
	return nil
}

// encodeSliceAny is a fast path for []any
func (e *Encoder) encodeSliceAny(s []any) error {
	e.EncodeArrayHeader(len(s))
	for _, v := range s {
		if err := e.Encode(v); err != nil {
			return err
		}
	}
	return nil
}

// encodeReflect encodes a value that has no fast path, using the codec for
// its type. A value that is not a pointer is copied first, because codecs
// read through a pointer.
func (e *Encoder) encodeReflect(v any) error {
	rv := reflect.ValueOf(v)
	t := rv.Type()
	if t.Kind() == reflect.Pointer {
		if rv.IsNil() {
			e.EncodeNil()
			return nil
		}
		return codecFor(t.Elem()).enc(e, rv.UnsafePointer())
	}
	c := codecFor(t)
	addressable := reflect.New(t)
	addressable.Elem().Set(rv)
	return c.enc(e, addressable.UnsafePointer())
}

// Thread-local encoders using a pool with get/put pattern
var encoderPool = sync.Pool{
	New: func() any { return NewEncoder(256) },
}

// Marshal encodes a Go value to msgpack bytes.
// The returned bytes are a copy and safe to retain.
func Marshal(v any) ([]byte, error) {
	e := encoderPool.Get().(*Encoder)
	e.Reset()

	if err := e.Encode(v); err != nil {
		encoderPool.Put(e)
		return nil, err
	}

	// Copy result before returning encoder to pool to avoid race conditions
	result := make([]byte, len(e.buf))
	copy(result, e.buf)
	encoderPool.Put(e)
	return result, nil
}
