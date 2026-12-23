package msgpck

import (
	"bytes"
	"reflect"
	"sync"
	"unsafe"
)

// StructEncoder encodes one struct type without the per-call type lookup that
// Marshal needs. Its output is identical to Marshal's. A StructEncoder is safe
// for concurrent use.
type StructEncoder[T any] struct {
	codec *typeCodec
}

var structEncoderCache sync.Map // reflect.Type -> *StructEncoder[T]

// GetStructEncoder returns the encoder for struct type T, creating it on first
// use. It panics if T is not a struct type.
func GetStructEncoder[T any]() *StructEncoder[T] {
	t := reflect.TypeFor[T]()
	if enc, ok := structEncoderCache.Load(t); ok {
		return enc.(*StructEncoder[T])
	}
	enc, _ := structEncoderCache.LoadOrStore(t, &StructEncoder[T]{codec: structCodecFor(t, "GetStructEncoder")})
	return enc.(*StructEncoder[T])
}

// structCodecFor returns the codec for t, panicking with a message that names
// the caller if t is not a struct type.
func structCodecFor(t reflect.Type, caller string) *typeCodec {
	if t.Kind() != reflect.Struct {
		panic("msgpck: " + caller + " requires a struct type, got " + t.String())
	}
	return codecFor(t)
}

// Encode encodes the struct to msgpack bytes that are safe to retain.
// It returns ErrNilPointer if src is nil.
// For zero-allocation encoding, use EncodeWith with your own Encoder.
func (se *StructEncoder[T]) Encode(src *T) ([]byte, error) {
	if src == nil {
		return nil, ErrNilPointer
	}
	e := encoderPool.Get().(*Encoder)
	e.Reset()
	defer encoderPool.Put(e)

	if err := se.codec.enc(e, unsafe.Pointer(src)); err != nil {
		return nil, err
	}
	return bytes.Clone(e.buf), nil
}

// EncodeWith appends the struct to a provided encoder, which is not reset
// first. Call e.Reset() before if the encoder holds earlier output you do not
// want. It returns ErrNilPointer if src is nil.
func (se *StructEncoder[T]) EncodeWith(e *Encoder, src *T) error {
	if src == nil {
		return ErrNilPointer
	}
	return se.codec.enc(e, unsafe.Pointer(src))
}
