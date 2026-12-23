package msgpck

import (
	"reflect"
	"unsafe"
)

// directKind identifies field types that Marshal and Unmarshal can access
// through a pointer instead of reflection. It depends only on memory layout,
// so named types such as `type ID int64` are included.
type directKind uint8

const (
	directNone directKind = iota // needs reflection
	directBool
	directInt
	directInt8
	directInt16
	directInt32
	directInt64
	directUint
	directUint8
	directUint16
	directUint32
	directUint64
	directFloat32
	directFloat64
	directString
	directBytes
	directInts
	directInt32s
	directInt64s
	directUint32s
	directUint64s
	directFloat32s
	directFloat64s
	directStrings
	directMapStringString
	directMapStringAny
)

var directScalars = map[reflect.Kind]directKind{
	reflect.Bool: directBool, reflect.String: directString,
	reflect.Int: directInt, reflect.Int8: directInt8, reflect.Int16: directInt16,
	reflect.Int32: directInt32, reflect.Int64: directInt64,
	reflect.Uint: directUint, reflect.Uint8: directUint8, reflect.Uint16: directUint16,
	reflect.Uint32: directUint32, reflect.Uint64: directUint64,
	reflect.Float32: directFloat32, reflect.Float64: directFloat64,
}

var directSlices = map[reflect.Kind]directKind{
	reflect.Uint8: directBytes, reflect.String: directStrings,
	reflect.Int: directInts, reflect.Int32: directInt32s, reflect.Int64: directInt64s,
	reflect.Uint32: directUint32s, reflect.Uint64: directUint64s,
	reflect.Float32: directFloat32s, reflect.Float64: directFloat64s,
}

// directKindOf returns how a field of type t can be accessed directly. Maps
// must match exactly because their layout is tied to the map type.
func directKindOf(t reflect.Type) directKind {
	switch t {
	case reflect.TypeFor[map[string]string]():
		return directMapStringString
	case reflect.TypeFor[map[string]any]():
		return directMapStringAny
	}
	if t.Kind() == reflect.Slice {
		return directSlices[t.Elem().Kind()]
	}
	return directScalars[t.Kind()]
}

// matchField returns the field named key, or nil. Input usually lists fields
// in declaration order, so the one after the previous match is tried first;
// next carries that position between calls. When names repeat, the first field
// always wins, as it would in a plain scan.
func (info *structInfo) matchField(key []byte, next *int) *fieldInfo {
	if i := *next; i < len(info.fields) {
		if f := &info.fields[i]; !f.shadowed && string(f.name) == string(key) {
			*next = i + 1
			return f
		}
	}
	for i := range info.fields {
		if f := &info.fields[i]; string(f.name) == string(key) {
			*next = i + 1
			return f
		}
	}
	return nil
}

// encodeDirect encodes the field at p. It reports false, writing nothing, if
// the field needs reflection.
func (e *Encoder) encodeDirect(p unsafe.Pointer, kind directKind) (bool, error) {
	switch kind {
	case directBool:
		e.EncodeBool(*(*bool)(p))
	case directInt:
		e.EncodeInt(int64(*(*int)(p)))
	case directInt8:
		e.EncodeInt(int64(*(*int8)(p)))
	case directInt16:
		e.EncodeInt(int64(*(*int16)(p)))
	case directInt32:
		e.EncodeInt(int64(*(*int32)(p)))
	case directInt64:
		e.EncodeInt(*(*int64)(p))
	case directUint:
		e.EncodeUint(uint64(*(*uint)(p)))
	case directUint8:
		e.EncodeUint(uint64(*(*uint8)(p)))
	case directUint16:
		e.EncodeUint(uint64(*(*uint16)(p)))
	case directUint32:
		e.EncodeUint(uint64(*(*uint32)(p)))
	case directUint64:
		e.EncodeUint(*(*uint64)(p))
	case directFloat32:
		e.EncodeFloat32(*(*float32)(p))
	case directFloat64:
		e.EncodeFloat64(*(*float64)(p))
	case directString:
		e.EncodeString(*(*string)(p))
	case directBytes:
		if b := *(*[]byte)(p); b != nil {
			e.EncodeBinary(b)
		} else {
			e.EncodeNil()
		}
	case directInts:
		encodeSliceWith(e, *(*[]int)(p), func(e *Encoder, v int) { e.EncodeInt(int64(v)) })
	case directInt32s:
		encodeSliceWith(e, *(*[]int32)(p), func(e *Encoder, v int32) { e.EncodeInt(int64(v)) })
	case directInt64s:
		encodeSliceWith(e, *(*[]int64)(p), (*Encoder).EncodeInt)
	case directUint32s:
		encodeSliceWith(e, *(*[]uint32)(p), func(e *Encoder, v uint32) { e.EncodeUint(uint64(v)) })
	case directUint64s:
		encodeSliceWith(e, *(*[]uint64)(p), (*Encoder).EncodeUint)
	case directFloat32s:
		encodeSliceWith(e, *(*[]float32)(p), (*Encoder).EncodeFloat32)
	case directFloat64s:
		encodeSliceWith(e, *(*[]float64)(p), (*Encoder).EncodeFloat64)
	case directStrings:
		encodeSliceWith(e, *(*[]string)(p), (*Encoder).EncodeString)
	case directMapStringString:
		m := *(*map[string]string)(p)
		if m == nil {
			e.EncodeNil()
			break
		}
		e.EncodeMapHeader(len(m))
		for k, v := range m {
			e.EncodeString(k)
			e.EncodeString(v)
		}
	case directMapStringAny:
		m := *(*map[string]any)(p)
		if m == nil {
			e.EncodeNil()
			break
		}
		return true, e.encodeMapStringAny(m)
	default:
		return false, nil
	}
	return true, nil
}

// encodeSliceWith encodes a slice, writing nil for a nil slice.
func encodeSliceWith[E any](e *Encoder, s []E, encode func(*Encoder, E)) {
	if s == nil {
		e.EncodeNil()
		return
	}
	e.EncodeArrayHeader(len(s))
	for _, v := range s {
		encode(e, v)
	}
}

// decodeStructField decodes the next value into field f of the struct rv,
// which starts at base.
func (d *Decoder) decodeStructField(rv reflect.Value, base unsafe.Pointer, f *fieldInfo) error {
	if f.direct == directNone {
		return d.decodeIntoValue(rv.FieldByIndex(f.index))
	}
	format, err := d.readByte()
	if err != nil {
		return err
	}
	if format == formatNil {
		rv.FieldByIndex(f.index).SetZero()
		return nil
	}
	p := unsafe.Add(base, f.offset)
	switch f.direct {
	case directBool:
		return storeDirect(d, p, format, (*Decoder).decodeValueBool)
	case directInt:
		return storeDirect(d, p, format, decodeAs[int, int64]((*Decoder).decodeValueInt))
	case directInt8:
		return storeDirect(d, p, format, decodeAs[int8, int64]((*Decoder).decodeValueInt))
	case directInt16:
		return storeDirect(d, p, format, decodeAs[int16, int64]((*Decoder).decodeValueInt))
	case directInt32:
		return storeDirect(d, p, format, decodeAs[int32, int64]((*Decoder).decodeValueInt))
	case directInt64:
		return storeDirect(d, p, format, (*Decoder).decodeValueInt)
	case directUint:
		return storeDirect(d, p, format, decodeAs[uint, uint64]((*Decoder).decodeValueUint))
	case directUint8:
		return storeDirect(d, p, format, decodeAs[uint8, uint64]((*Decoder).decodeValueUint))
	case directUint16:
		return storeDirect(d, p, format, decodeAs[uint16, uint64]((*Decoder).decodeValueUint))
	case directUint32:
		return storeDirect(d, p, format, decodeAs[uint32, uint64]((*Decoder).decodeValueUint))
	case directUint64:
		return storeDirect(d, p, format, (*Decoder).decodeValueUint)
	case directFloat32:
		return storeDirect(d, p, format, decodeAs[float32, float64]((*Decoder).decodeValueFloat))
	case directFloat64:
		return storeDirect(d, p, format, (*Decoder).decodeValueFloat)
	case directString:
		return storeDirect(d, p, format, (*Decoder).decodeOwnedString)
	case directBytes:
		return storeDirect(d, p, format, func(d *Decoder, format byte) ([]byte, error) {
			b, err := d.decodeValueBytes(format)
			return append([]byte{}, b...), err
		})
	case directInts:
		return decodeSliceDirect(d, p, format, decodeAs[int, int64]((*Decoder).decodeValueInt))
	case directInt32s:
		return decodeSliceDirect(d, p, format, decodeAs[int32, int64]((*Decoder).decodeValueInt))
	case directInt64s:
		return decodeSliceDirect(d, p, format, (*Decoder).decodeValueInt)
	case directUint32s:
		return decodeSliceDirect(d, p, format, decodeAs[uint32, uint64]((*Decoder).decodeValueUint))
	case directUint64s:
		return decodeSliceDirect(d, p, format, (*Decoder).decodeValueUint)
	case directFloat32s:
		return decodeSliceDirect(d, p, format, decodeAs[float32, float64]((*Decoder).decodeValueFloat))
	case directFloat64s:
		return decodeSliceDirect(d, p, format, (*Decoder).decodeValueFloat)
	case directStrings:
		return decodeSliceDirect(d, p, format, (*Decoder).decodeOwnedString)
	case directMapStringString:
		return d.decodeStringMapDirect((*map[string]string)(p), format)
	default:
		d.pos--
		return d.decodeIntoValue(rv.FieldByIndex(f.index))
	}
}

// directNumber lists the types numeric fields are converted between.
type directNumber interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~float32 | ~float64
}

// decodeAs adapts a decoder of a wide numeric type to a narrower one,
// truncating as reflect's setters do.
func decodeAs[To, From directNumber](decode func(*Decoder, byte) (From, error)) func(*Decoder, byte) (To, error) {
	return func(d *Decoder, format byte) (To, error) {
		v, err := decode(d, format)
		return To(v), err
	}
}

// storeDirect decodes a value and stores it at p, leaving p alone on error.
func storeDirect[E any](d *Decoder, p unsafe.Pointer, format byte, decode func(*Decoder, byte) (E, error)) error {
	v, err := decode(d, format)
	if err != nil {
		return err
	}
	*(*E)(p) = v
	return nil
}

// decodeElem decodes one slice element, map key or map value. Nil decodes to
// the zero value.
func decodeElem[E any](d *Decoder, decode func(*Decoder, byte) (E, error)) (E, error) {
	var zero E
	format, err := d.readByte()
	if err != nil || format == formatNil {
		return zero, err
	}
	return decode(d, format)
}

// decodeSliceDirect decodes an array into the slice at p.
func decodeSliceDirect[E any](d *Decoder, p unsafe.Pointer, format byte, decode func(*Decoder, byte) (E, error)) error {
	length, err := d.parseArrayLen(format)
	if err != nil {
		return err
	}
	if err := d.validateArrayLen(length); err != nil {
		return err
	}
	if err := d.enterContainer(); err != nil {
		return err
	}
	defer d.leaveContainer()

	s := make([]E, length)
	for i := range s {
		if s[i], err = decodeElem(d, decode); err != nil {
			return err
		}
	}
	*(*[]E)(p) = s
	return nil
}

// decodeStringMapDirect decodes a map into m, adding to it if it is not nil.
func (d *Decoder) decodeStringMapDirect(m *map[string]string, format byte) error {
	length, err := d.parseMapLen(format)
	if err != nil {
		return err
	}
	if err := d.validateMapLen(length); err != nil {
		return err
	}
	if err := d.enterContainer(); err != nil {
		return err
	}
	defer d.leaveContainer()

	if *m == nil {
		*m = make(map[string]string, length)
	}
	for i := 0; i < length; i++ {
		key, err := decodeElem(d, (*Decoder).decodeOwnedString)
		if err != nil {
			return err
		}
		val, err := decodeElem(d, (*Decoder).decodeOwnedString)
		if err != nil {
			return err
		}
		(*m)[key] = val
	}
	return nil
}

// decodeValueBool decodes a bool from its format byte.
func (d *Decoder) decodeValueBool(format byte) (bool, error) {
	switch format {
	case formatTrue:
		return true, nil
	case formatFalse:
		return false, nil
	default:
		return false, ErrTypeMismatch
	}
}

// decodeOwnedString decodes a string into its own memory.
func (d *Decoder) decodeOwnedString(format byte) (string, error) {
	b, err := d.decodeValueString(format)
	return string(b), err
}
