package msgpck

import (
	"reflect"
	"unsafe"
)

// sliceHeader mirrors the memory layout of a slice.
type sliceHeader struct {
	Data unsafe.Pointer
	Len  int
	Cap  int
}

// intSliceCodec handles slices whose elements are based on the signed integer E.
func intSliceCodec[E signedInt](c *typeCodec) {
	lo, hi := intLimits[E]()
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		s := *(*[]E)(p)
		if s == nil {
			e.EncodeNil()
			return nil
		}
		e.EncodeArrayHeader(len(s))
		for _, v := range s {
			e.EncodeInt(int64(v))
		}
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		n, isNil, err := d.arrayStart()
		if err != nil || isNil {
			if isNil {
				*(*[]E)(p) = nil
			}
			return err
		}
		s := make([]E, n)
		for i := range s {
			v, err := d.intValue(lo, hi)
			if err != nil {
				return err
			}
			s[i] = E(v)
		}
		d.leaveContainer()
		*(*[]E)(p) = s
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return len(*(*[]E)(p)) == 0 }
}

// uintSliceCodec handles slices whose elements are based on the unsigned integer E.
func uintSliceCodec[E unsignedInt](c *typeCodec) {
	limit := uintLimit[E]()
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		s := *(*[]E)(p)
		if s == nil {
			e.EncodeNil()
			return nil
		}
		e.EncodeArrayHeader(len(s))
		for _, v := range s {
			e.EncodeUint(uint64(v))
		}
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		n, isNil, err := d.arrayStart()
		if err != nil || isNil {
			if isNil {
				*(*[]E)(p) = nil
			}
			return err
		}
		s := make([]E, n)
		for i := range s {
			v, err := d.uintValue(limit)
			if err != nil {
				return err
			}
			s[i] = E(v)
		}
		d.leaveContainer()
		*(*[]E)(p) = s
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return len(*(*[]E)(p)) == 0 }
}

// float64SliceCodec handles slices whose elements are based on float64.
func float64SliceCodec(c *typeCodec) {
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		s := *(*[]float64)(p)
		if s == nil {
			e.EncodeNil()
			return nil
		}
		e.EncodeArrayHeader(len(s))
		for _, v := range s {
			e.EncodeFloat64(v)
		}
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		n, isNil, err := d.arrayStart()
		if err != nil || isNil {
			if isNil {
				*(*[]float64)(p) = nil
			}
			return err
		}
		s := make([]float64, n)
		for i := range s {
			if s[i], err = d.floatValue(); err != nil {
				return err
			}
		}
		d.leaveContainer()
		*(*[]float64)(p) = s
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return len(*(*[]float64)(p)) == 0 }
}

// stringSliceCodec handles slices whose elements are based on string.
func stringSliceCodec(c *typeCodec) {
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		s := *(*[]string)(p)
		if s == nil {
			e.EncodeNil()
			return nil
		}
		e.EncodeArrayHeader(len(s))
		for _, v := range s {
			e.EncodeString(v)
		}
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		n, isNil, err := d.arrayStart()
		if err != nil || isNil {
			if isNil {
				*(*[]string)(p) = nil
			}
			return err
		}
		s := make([]string, n)
		for i := range s {
			if s[i], err = d.stringValue(); err != nil {
				return err
			}
		}
		d.leaveContainer()
		*(*[]string)(p) = s
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return len(*(*[]string)(p)) == 0 }
}

// genericSliceCodec handles a slice of any element type through the element codec.
func genericSliceCodec(c *typeCodec, t reflect.Type, elem *typeCodec) {
	size := t.Elem().Size()
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		h := (*sliceHeader)(p)
		if h.Data == nil {
			e.EncodeNil()
			return nil
		}
		e.EncodeArrayHeader(h.Len)
		for i := 0; i < h.Len; i++ {
			if err := elem.enc(e, unsafe.Add(h.Data, uintptr(i)*size)); err != nil {
				return err
			}
		}
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		n, isNil, err := d.arrayStart()
		if err != nil {
			return err
		}
		target := reflect.NewAt(t, p).Elem()
		if isNil {
			target.SetZero()
			return nil
		}
		s := reflect.MakeSlice(t, n, n)
		base := s.UnsafePointer()
		for i := 0; i < n; i++ {
			if err := elem.dec(d, unsafe.Add(base, uintptr(i)*size)); err != nil {
				return err
			}
		}
		d.leaveContainer()
		target.Set(s)
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return (*sliceHeader)(p).Len == 0 }
}

// arrayCodec handles fixed-size arrays. When decoding, extra input elements
// are skipped and array elements the input does not reach are set to zero, as
// encoding/json does.
func arrayCodec(c *typeCodec, t reflect.Type, elem *typeCodec) {
	length, size := t.Len(), t.Elem().Size()
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		e.EncodeArrayHeader(length)
		for i := 0; i < length; i++ {
			if err := elem.enc(e, unsafe.Add(p, uintptr(i)*size)); err != nil {
				return err
			}
		}
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		n, isNil, err := d.arrayStart()
		if err != nil {
			return err
		}
		if isNil {
			reflect.NewAt(t, p).Elem().SetZero()
			return nil
		}
		for i := 0; i < n; i++ {
			if i >= length {
				err = d.skipValues(1)
			} else {
				err = elem.dec(d, unsafe.Add(p, uintptr(i)*size))
			}
			if err != nil {
				return err
			}
		}
		if n < length {
			rest := reflect.NewAt(t, p).Elem().Slice(n, length)
			rest.Clear()
		}
		d.leaveContainer()
		return nil
	}
	c.empty = func(unsafe.Pointer) bool { return length == 0 }
}

// pointerCodec handles pointers. Nil decodes to a nil pointer; anything else
// decodes into the existing pointee, allocating one if the pointer is nil.
func pointerCodec(c *typeCodec, t reflect.Type, elem *typeCodec) {
	elemType := t.Elem()
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		target := *(*unsafe.Pointer)(p)
		if target == nil {
			e.EncodeNil()
			return nil
		}
		return elem.enc(e, target)
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		format, err := d.peekByte()
		if err != nil {
			return err
		}
		if format == formatNil {
			d.pos++
			*(*unsafe.Pointer)(p) = nil
			return nil
		}
		target := *(*unsafe.Pointer)(p)
		if target == nil {
			target = reflect.New(elemType).UnsafePointer()
			*(*unsafe.Pointer)(p) = target
		}
		return elem.dec(d, target)
	}
	c.empty = func(p unsafe.Pointer) bool { return *(*unsafe.Pointer)(p) == nil }
}

// interfaceCodec handles interface types. Values of any interface type can be
// encoded, but only the empty interface can be decoded into.
func interfaceCodec(c *typeCodec, t reflect.Type) {
	if t.NumMethod() == 0 {
		c.enc = func(e *Encoder, p unsafe.Pointer) error { return e.Encode(*(*any)(p)) }
		c.dec = func(d *Decoder, p unsafe.Pointer) error {
			v, err := decodeAnyValue(d, d.zeroCopy)
			if err != nil {
				return err
			}
			*(*any)(p) = v
			return nil
		}
		c.empty = func(p unsafe.Pointer) bool { return *(*any)(p) == nil }
		return
	}
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		v := reflect.NewAt(t, p).Elem()
		if v.IsNil() {
			e.EncodeNil()
			return nil
		}
		return e.Encode(v.Interface())
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		format, err := d.peekByte()
		if err != nil {
			return err
		}
		if format != formatNil {
			return ErrUnsupportedType
		}
		d.pos++
		reflect.NewAt(t, p).Elem().SetZero()
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return reflect.NewAt(t, p).Elem().IsNil() }
}

// stringStringMapCodec handles map[string]string.
func stringStringMapCodec(c *typeCodec) {
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		m := *(*map[string]string)(p)
		if m == nil {
			e.EncodeNil()
			return nil
		}
		e.EncodeMapHeader(len(m))
		for k, v := range m {
			e.EncodeString(k)
			e.EncodeString(v)
		}
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		m := (*map[string]string)(p)
		n, isNil, err := d.mapStart()
		if err != nil || isNil {
			if isNil {
				*m = nil
			}
			return err
		}
		if *m == nil {
			*m = make(map[string]string, n)
		}
		for i := 0; i < n; i++ {
			key, err := d.stringValue()
			if err != nil {
				return err
			}
			if (*m)[key], err = d.stringValue(); err != nil {
				return err
			}
		}
		d.leaveContainer()
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return len(*(*map[string]string)(p)) == 0 }
}

// stringAnyMapCodec handles map[string]any.
func stringAnyMapCodec(c *typeCodec) {
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		return e.encodeMapStringAny(*(*map[string]any)(p))
	}
	c.dec = decodeIntoMapStringAny
	c.empty = func(p unsafe.Pointer) bool { return len(*(*map[string]any)(p)) == 0 }
}

// decodeIntoMapStringAny decodes a map into the map[string]any at p, adding
// to the map if it is not nil.
func decodeIntoMapStringAny(d *Decoder, p unsafe.Pointer) error {
	m := (*map[string]any)(p)
	n, isNil, err := d.mapStart()
	if err != nil || isNil {
		if isNil {
			*m = nil
		}
		return err
	}
	if *m == nil {
		*m = make(map[string]any, n)
	}
	if err := fillMapStringAny(d, *m, n, d.zeroCopy); err != nil {
		return err
	}
	d.leaveContainer()
	return nil
}

// stringMapCodec handles map[string]V for the built-in type V.
func stringMapCodec[V any](c *typeCodec, elem *typeCodec) {
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		m := *(*map[string]V)(p)
		if m == nil {
			e.EncodeNil()
			return nil
		}
		e.EncodeMapHeader(len(m))
		var slot V
		for k, v := range m {
			e.EncodeString(k)
			slot = v
			if err := elem.enc(e, unsafe.Pointer(&slot)); err != nil {
				return err
			}
		}
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		m := (*map[string]V)(p)
		n, isNil, err := d.mapStart()
		if err != nil || isNil {
			if isNil {
				*m = nil
			}
			return err
		}
		if *m == nil {
			*m = make(map[string]V, n)
		}
		var slot V
		for i := 0; i < n; i++ {
			key, err := d.stringValue()
			if err != nil {
				return err
			}
			if err := elem.dec(d, unsafe.Pointer(&slot)); err != nil {
				return err
			}
			(*m)[key] = slot
		}
		d.leaveContainer()
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return len(*(*map[string]V)(p)) == 0 }
}

// genericMapCodec handles any other map type through reflection, reusing one
// key and one value holder for all entries.
func genericMapCodec(c *typeCodec, t reflect.Type, key, elem *typeCodec) {
	keyType, elemType := t.Key(), t.Elem()
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		m := reflect.NewAt(t, p).Elem()
		if m.IsNil() {
			e.EncodeNil()
			return nil
		}
		e.EncodeMapHeader(m.Len())
		k, v := reflect.New(keyType), reflect.New(elemType)
		for iter := m.MapRange(); iter.Next(); {
			k.Elem().SetIterKey(iter)
			v.Elem().SetIterValue(iter)
			if err := key.enc(e, k.UnsafePointer()); err != nil {
				return err
			}
			if err := elem.enc(e, v.UnsafePointer()); err != nil {
				return err
			}
		}
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		n, isNil, err := d.mapStart()
		if err != nil {
			return err
		}
		m := reflect.NewAt(t, p).Elem()
		if isNil {
			m.SetZero()
			return nil
		}
		if m.IsNil() {
			m.Set(reflect.MakeMapWithSize(t, n))
		}
		k, v := reflect.New(keyType), reflect.New(elemType)
		for i := 0; i < n; i++ {
			k.Elem().SetZero()
			v.Elem().SetZero()
			if err := key.dec(d, k.UnsafePointer()); err != nil {
				return err
			}
			if !k.Elem().Comparable() {
				return ErrTypeMismatch
			}
			if err := elem.dec(d, v.UnsafePointer()); err != nil {
				return err
			}
			m.SetMapIndex(k.Elem(), v.Elem())
		}
		d.leaveContainer()
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return reflect.NewAt(t, p).Elem().Len() == 0 }
}
