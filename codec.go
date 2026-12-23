package msgpck

import (
	"reflect"
	"sync"
	"time"
	"unsafe"
)

// typeCodec encodes and decodes values of one Go type through a pointer to
// the value. Marshal, Unmarshal, Encoder.Encode, Decoder.DecodeStruct and the
// cached struct codecs all use the same typeCodec for a type, which is what
// keeps their output and their errors identical.
type typeCodec struct {
	// enc appends the value at p to e
	enc func(e *Encoder, p unsafe.Pointer) error
	// dec reads one value from d into p; nil resets p to its zero value
	dec func(d *Decoder, p unsafe.Pointer) error
	// empty reports whether the value at p is omitted by omitempty
	empty func(p unsafe.Pointer) bool
}

var (
	codecCache sync.Map // reflect.Type -> *typeCodec
	codecMu    sync.Mutex

	timeType   = reflect.TypeFor[time.Time]()
	extType    = reflect.TypeFor[Ext]()
	stringType = reflect.TypeFor[string]()
)

// codecFor returns the codec for t, building it on first use.
func codecFor(t reflect.Type) *typeCodec {
	if c, ok := codecCache.Load(t); ok {
		return c.(*typeCodec)
	}
	codecMu.Lock()
	defer codecMu.Unlock()
	b := codecBuilder{pending: map[reflect.Type]*typeCodec{}}
	c := b.get(t)
	for typ, built := range b.pending {
		codecCache.Store(typ, built)
	}
	return c
}

// codecBuilder builds the codecs for a type and everything it refers to.
// Codecs are published only once all of them are complete, and a type that
// refers to itself receives the pointer to its own unfinished codec.
type codecBuilder struct {
	pending map[reflect.Type]*typeCodec
}

// get returns the codec for t, which may still be under construction.
func (b *codecBuilder) get(t reflect.Type) *typeCodec {
	if c, ok := codecCache.Load(t); ok {
		return c.(*typeCodec)
	}
	if c, ok := b.pending[t]; ok {
		return c
	}
	c := &typeCodec{}
	b.pending[t] = c
	b.fill(c, t)
	return c
}

// fill sets the functions of c for type t.
func (b *codecBuilder) fill(c *typeCodec, t reflect.Type) {
	switch t {
	case timeType:
		timeCodec(c)
		return
	case extType:
		extCodec(c)
		return
	}
	switch t.Kind() {
	case reflect.Bool:
		boolCodec(c)
	case reflect.Int:
		intCodec[int](c)
	case reflect.Int8:
		intCodec[int8](c)
	case reflect.Int16:
		intCodec[int16](c)
	case reflect.Int32:
		intCodec[int32](c)
	case reflect.Int64:
		intCodec[int64](c)
	case reflect.Uint:
		uintCodec[uint](c)
	case reflect.Uint8:
		uintCodec[uint8](c)
	case reflect.Uint16:
		uintCodec[uint16](c)
	case reflect.Uint32:
		uintCodec[uint32](c)
	case reflect.Uint64:
		uintCodec[uint64](c)
	case reflect.Float32:
		float32Codec(c)
	case reflect.Float64:
		float64Codec(c)
	case reflect.String:
		stringCodec(c)
	case reflect.Slice:
		b.sliceCodec(c, t)
	case reflect.Array:
		arrayCodec(c, t, b.get(t.Elem()))
	case reflect.Map:
		b.mapCodec(c, t)
	case reflect.Pointer:
		pointerCodec(c, t, b.get(t.Elem()))
	case reflect.Struct:
		b.structCodec(c, t)
	case reflect.Interface:
		interfaceCodec(c, t)
	default:
		unsupportedCodec(c)
	}
}

// sliceCodec picks a slice codec by element kind. Scalar elements get a loop
// without per-element indirection; everything else goes through the element codec.
func (b *codecBuilder) sliceCodec(c *typeCodec, t reflect.Type) {
	switch t.Elem().Kind() {
	case reflect.Uint8:
		bytesCodec(c)
	case reflect.Int:
		intSliceCodec[int](c)
	case reflect.Int8:
		intSliceCodec[int8](c)
	case reflect.Int16:
		intSliceCodec[int16](c)
	case reflect.Int32:
		intSliceCodec[int32](c)
	case reflect.Int64:
		intSliceCodec[int64](c)
	case reflect.Uint:
		uintSliceCodec[uint](c)
	case reflect.Uint16:
		uintSliceCodec[uint16](c)
	case reflect.Uint32:
		uintSliceCodec[uint32](c)
	case reflect.Uint64:
		uintSliceCodec[uint64](c)
	case reflect.Float64:
		float64SliceCodec(c)
	case reflect.String:
		stringSliceCodec(c)
	default:
		genericSliceCodec(c, t, b.get(t.Elem()))
	}
}

// mapCodec picks a map codec. Maps from string to a built-in type avoid
// reflection; the types must match exactly because a map's memory layout
// belongs to its type.
func (b *codecBuilder) mapCodec(c *typeCodec, t reflect.Type) {
	if t.Key() == stringType {
		elem := b.get(t.Elem())
		switch t.Elem() {
		case stringType:
			stringStringMapCodec(c)
			return
		case reflect.TypeFor[any]():
			stringAnyMapCodec(c)
			return
		case reflect.TypeFor[int]():
			stringMapCodec[int](c, elem)
			return
		case reflect.TypeFor[int64]():
			stringMapCodec[int64](c, elem)
			return
		case reflect.TypeFor[int32]():
			stringMapCodec[int32](c, elem)
			return
		case reflect.TypeFor[uint64]():
			stringMapCodec[uint64](c, elem)
			return
		case reflect.TypeFor[uint32]():
			stringMapCodec[uint32](c, elem)
			return
		case reflect.TypeFor[float64]():
			stringMapCodec[float64](c, elem)
			return
		case reflect.TypeFor[bool]():
			stringMapCodec[bool](c, elem)
			return
		}
	}
	genericMapCodec(c, t, b.get(t.Key()), b.get(t.Elem()))
}

// unsupportedCodec rejects types that have no msgpack representation, such
// as channels and functions.
func unsupportedCodec(c *typeCodec) {
	c.enc = func(*Encoder, unsafe.Pointer) error { return ErrUnsupportedType }
	c.dec = func(*Decoder, unsafe.Pointer) error { return ErrUnsupportedType }
	c.empty = func(unsafe.Pointer) bool { return false }
}
