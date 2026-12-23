package msgpck

import (
	"reflect"
	"sync"
	"unsafe"
)

// StructDecoder decodes one struct type without the per-call type lookup that
// Unmarshal needs. It accepts the same input as Unmarshal and reports the same
// errors. A StructDecoder is safe for concurrent use.
type StructDecoder[T any] struct {
	codec    *typeCodec
	zeroCopy bool
}

var (
	structDecoderCache         sync.Map // reflect.Type -> *StructDecoder[T]
	structDecoderZeroCopyCache sync.Map
)

// GetStructDecoder returns the decoder for struct type T, creating it on first
// use. It panics if T is not a struct type.
//
// With zeroCopy false, decoded values own their memory and the input may be
// reused freely. This is the right choice unless profiling says otherwise.
//
// WARNING: with zeroCopy true, decoded strings (including map keys), []byte
// values and extension data share memory with the input instead of being
// copied. While any of them is in use:
//   - Do not modify or reuse the input. Strings would silently change, and maps
//     keyed by them would stop finding their entries. Take particular care with
//     pooled buffers and buffers passed to Read.
//   - Do not write or append to a decoded []byte, which can overwrite the input.
//   - Do not unmap or free input that Go does not manage, such as a
//     memory-mapped file. Later access can crash the program.
//
// A single retained string also keeps the whole input in memory. Use
// strings.Clone or bytes.Clone for values that must outlive the input.
func GetStructDecoder[T any](zeroCopy bool) *StructDecoder[T] {
	t := reflect.TypeFor[T]()
	cache := &structDecoderCache
	if zeroCopy {
		cache = &structDecoderZeroCopyCache
	}
	if dec, ok := cache.Load(t); ok {
		return dec.(*StructDecoder[T])
	}
	dec, _ := cache.LoadOrStore(t, &StructDecoder[T]{codec: structCodecFor(t, "GetStructDecoder"), zeroCopy: zeroCopy})
	return dec.(*StructDecoder[T])
}

// ZeroCopy returns a zero-copy version of this decoder, leaving sd unchanged.
//
// WARNING: decoded strings and []byte values share memory with the input. See
// [GetStructDecoder] for what that requires of the caller.
func (sd *StructDecoder[T]) ZeroCopy() *StructDecoder[T] {
	zc := *sd
	zc.zeroCopy = true
	return &zc
}

// Decode decodes msgpack data into the struct, following the rules described
// at [Unmarshal]. It returns ErrNilPointer if dst is nil.
func (sd *StructDecoder[T]) Decode(data []byte, dst *T) error {
	d := decoderPool.Get().(*Decoder)
	err := sd.DecodeWith(d, data, dst)
	decoderPool.Put(d)
	return err
}

// DecodeWith decodes msgpack data using a provided decoder, which is reset
// with data first. Use this to avoid pool overhead when you manage your own
// decoder, or to apply the limits of a decoder made with NewDecoderWithConfig.
func (sd *StructDecoder[T]) DecodeWith(d *Decoder, data []byte, dst *T) error {
	if dst == nil {
		return ErrNilPointer
	}
	d.Reset(data)
	d.zeroCopy = sd.zeroCopy
	err := sd.codec.dec(d, unsafe.Pointer(dst))
	d.zeroCopy = false
	return err
}
