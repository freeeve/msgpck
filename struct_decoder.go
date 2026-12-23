package msgpck

import (
	"reflect"
	"slices"
	"sync"
	"unsafe"
)

// StructDecoder is a pre-registered decoder for a specific struct type.
// Create once, reuse many times for best performance.
type StructDecoder[T any] struct {
	fields   []structField
	zeroCopy bool // if true, strings point into input buffer (no alloc)
}

type structField struct {
	name      string       // msgpack field name
	offset    uintptr      // field offset in struct
	kind      reflect.Kind // field kind
	typ       reflect.Type // full field type
	elem      reflect.Type // for slices/arrays/maps: element type; for pointers: pointed-to type
	stringKey bool         // for maps: whether the key kind is string
}

// newStructField describes a value of type t located offset bytes into its parent.
func newStructField(name string, offset uintptr, t reflect.Type) structField {
	sf := structField{name: name, offset: offset, kind: t.Kind(), typ: t}
	switch sf.kind {
	case reflect.Slice, reflect.Array, reflect.Ptr:
		sf.elem = t.Elem()
	case reflect.Map:
		sf.elem = t.Elem()
		sf.stringKey = t.Key().Kind() == reflect.String
	}
	return sf
}

// parseStructTagName extracts the field name from a msgpack struct tag.
// Handles "name,omitempty" style tags by extracting just the name part, and
// falls back to defaultName when the tag names no field (e.g. ",omitempty").
func parseStructTagName(tag, defaultName string) string {
	name, _ := parseFieldTag(tag, defaultName)
	return name
}

// newStructDecoder creates a reusable decoder for type T.
// Caches field information for fast repeated decoding.
// Use .ZeroCopy() for zero-allocation decoding when input buffer outlives result.
func newStructDecoder[T any]() *StructDecoder[T] {
	var zero T
	t := reflect.TypeOf(zero)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}

	dec := &StructDecoder[T]{
		fields: make([]structField, 0, t.NumField()),
	}

	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}

		name := parseStructTagName(f.Tag.Get("msgpack"), f.Name)
		if name == "-" {
			continue
		}

		// The first of several fields with one name receives the value
		if !slices.ContainsFunc(dec.fields, func(sf structField) bool { return sf.name == name }) {
			dec.fields = append(dec.fields, newStructField(name, f.Offset, f.Type))
		}
	}

	return dec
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

// Decode decodes msgpack data into the struct.
// This is the fast path - single pass, no intermediate allocations.
func (sd *StructDecoder[T]) Decode(data []byte, dst *T) error {
	d := decoderPool.Get().(*Decoder)
	d.Reset(data)
	err := sd.decodeInto(d, unsafe.Pointer(dst))
	decoderPool.Put(d)
	return err
}

// DecodeWith decodes msgpack data using a provided decoder.
// Use this to avoid pool overhead when you manage your own decoder.
// The decoder will be reset with the provided data before decoding.
func (sd *StructDecoder[T]) DecodeWith(d *Decoder, data []byte, dst *T) error {
	d.Reset(data)
	return sd.decodeInto(d, unsafe.Pointer(dst))
}

func (sd *StructDecoder[T]) decodeInto(d *Decoder, ptr unsafe.Pointer) error {
	format, err := d.readByte()
	if err != nil {
		return err
	}

	if format == formatNil {
		return nil
	}

	// Inline map length parsing for performance
	var mapLen int
	if isFixmap(format) {
		mapLen = fixmapLen(format)
	} else if format == formatMap16 {
		n, err := d.readUint16()
		if err != nil {
			return err
		}
		mapLen = int(n)
	} else if format == formatMap32 {
		n, err := d.readUint32()
		if err != nil {
			return err
		}
		mapLen = int(n)
	} else {
		return ErrTypeMismatch
	}

	if err := d.validateMapLen(mapLen); err != nil {
		return err
	}

	next := 0
	// Single pass: read each key-value and match to registered fields
	for i := 0; i < mapLen; i++ {
		// Read key
		keyBytes, err := d.readStringBytes()
		if err != nil {
			return err
		}
		key := unsafe.String(unsafe.SliceData(keyBytes), len(keyBytes))

		// Input usually lists fields in declaration order, so try the one after
		// the previous match before scanning
		var field *structField
		if next < len(sd.fields) && sd.fields[next].name == key {
			field = &sd.fields[next]
			next++
		} else {
			for i := range sd.fields {
				if sd.fields[i].name == key {
					field = &sd.fields[i]
					next = i + 1
					break
				}
			}
		}

		if field == nil {
			// Skip unknown field
			if _, err := d.Decode(); err != nil {
				return err
			}
			continue
		}

		// Decode directly into struct field
		fieldPtr := unsafe.Add(ptr, field.offset)
		if err := sd.decodeField(d, fieldPtr, field); err != nil {
			return err
		}
	}

	return nil
}

func (sd *StructDecoder[T]) decodeField(d *Decoder, ptr unsafe.Pointer, field *structField) error {
	format, err := d.readByte()
	if err != nil {
		return err
	}

	if format == formatNil {
		return nil // leave as zero value
	}

	switch field.kind {
	case reflect.String:
		s, err := sd.decodeString(d, format)
		if err != nil {
			return err
		}
		*(*string)(ptr) = s

	case reflect.Int:
		v, err := decodeInt(d, format)
		if err != nil {
			return err
		}
		*(*int)(ptr) = int(v)

	case reflect.Int64:
		v, err := decodeInt(d, format)
		if err != nil {
			return err
		}
		*(*int64)(ptr) = v

	case reflect.Int32:
		v, err := decodeInt(d, format)
		if err != nil {
			return err
		}
		*(*int32)(ptr) = int32(v)

	case reflect.Int16:
		v, err := decodeInt(d, format)
		if err != nil {
			return err
		}
		*(*int16)(ptr) = int16(v)

	case reflect.Int8:
		v, err := decodeInt(d, format)
		if err != nil {
			return err
		}
		*(*int8)(ptr) = int8(v)

	case reflect.Uint:
		v, err := decodeUint(d, format)
		if err != nil {
			return err
		}
		*(*uint)(ptr) = uint(v)

	case reflect.Uint64:
		v, err := decodeUint(d, format)
		if err != nil {
			return err
		}
		*(*uint64)(ptr) = v

	case reflect.Uint32:
		v, err := decodeUint(d, format)
		if err != nil {
			return err
		}
		*(*uint32)(ptr) = uint32(v)

	case reflect.Uint16:
		v, err := decodeUint(d, format)
		if err != nil {
			return err
		}
		*(*uint16)(ptr) = uint16(v)

	case reflect.Uint8:
		v, err := decodeUint(d, format)
		if err != nil {
			return err
		}
		*(*uint8)(ptr) = uint8(v)

	case reflect.Float64:
		v, err := decodeFloat(d, format)
		if err != nil {
			return err
		}
		*(*float64)(ptr) = v

	case reflect.Float32:
		v, err := decodeFloat(d, format)
		if err != nil {
			return err
		}
		*(*float32)(ptr) = float32(v)

	case reflect.Bool:
		if format == formatTrue {
			*(*bool)(ptr) = true
		} else if format == formatFalse {
			*(*bool)(ptr) = false
		} else {
			return ErrTypeMismatch
		}

	case reflect.Slice:
		switch field.elem.Kind() {
		case reflect.String:
			arr, err := sd.decodeStringSlice(d, format)
			if err != nil {
				return err
			}
			*(*[]string)(ptr) = arr
		case reflect.Uint8:
			b, err := sd.decodeBytes(d, format)
			if err != nil {
				return err
			}
			*(*[]byte)(ptr) = b
		case reflect.Int64:
			arr, err := sd.decodeInt64Slice(d, format)
			if err != nil {
				return err
			}
			*(*[]int64)(ptr) = arr
		case reflect.Int:
			arr, err := sd.decodeIntSlice(d, format)
			if err != nil {
				return err
			}
			*(*[]int)(ptr) = arr
		case reflect.Int32:
			arr, err := sd.decodeInt32Slice(d, format)
			if err != nil {
				return err
			}
			*(*[]int32)(ptr) = arr
		case reflect.Int16:
			arr, err := sd.decodeInt16Slice(d, format)
			if err != nil {
				return err
			}
			*(*[]int16)(ptr) = arr
		case reflect.Int8:
			arr, err := sd.decodeInt8Slice(d, format)
			if err != nil {
				return err
			}
			*(*[]int8)(ptr) = arr
		case reflect.Uint64:
			arr, err := sd.decodeUint64Slice(d, format)
			if err != nil {
				return err
			}
			*(*[]uint64)(ptr) = arr
		case reflect.Uint:
			arr, err := sd.decodeUintSlice(d, format)
			if err != nil {
				return err
			}
			*(*[]uint)(ptr) = arr
		case reflect.Uint32:
			arr, err := sd.decodeUint32Slice(d, format)
			if err != nil {
				return err
			}
			*(*[]uint32)(ptr) = arr
		case reflect.Uint16:
			arr, err := sd.decodeUint16Slice(d, format)
			if err != nil {
				return err
			}
			*(*[]uint16)(ptr) = arr
		case reflect.Float64:
			arr, err := sd.decodeFloat64Slice(d, format)
			if err != nil {
				return err
			}
			*(*[]float64)(ptr) = arr
		case reflect.Float32:
			arr, err := sd.decodeFloat32Slice(d, format)
			if err != nil {
				return err
			}
			*(*[]float32)(ptr) = arr
		default:
			return sd.decodeGenericSlice(d, ptr, field, format)
		}

	case reflect.Array:
		return sd.decodeGenericArray(d, ptr, field, format)

	case reflect.Map:
		if !field.stringKey {
			return sd.decodeGenericMap(d, ptr, field, format)
		}
		switch field.elem.Kind() {
		case reflect.String:
			m, err := sd.decodeStringMap(d, format)
			if err != nil {
				return err
			}
			*(*map[string]string)(ptr) = m
		case reflect.Int:
			m, err := sd.decodeMapStringInt(d, format)
			if err != nil {
				return err
			}
			*(*map[string]int)(ptr) = m
		case reflect.Int64:
			m, err := sd.decodeMapStringInt64(d, format)
			if err != nil {
				return err
			}
			*(*map[string]int64)(ptr) = m
		case reflect.Int32:
			m, err := sd.decodeMapStringInt32(d, format)
			if err != nil {
				return err
			}
			*(*map[string]int32)(ptr) = m
		case reflect.Uint64:
			m, err := sd.decodeMapStringUint64(d, format)
			if err != nil {
				return err
			}
			*(*map[string]uint64)(ptr) = m
		case reflect.Uint32:
			m, err := sd.decodeMapStringUint32(d, format)
			if err != nil {
				return err
			}
			*(*map[string]uint32)(ptr) = m
		case reflect.Float64:
			m, err := sd.decodeMapStringFloat64(d, format)
			if err != nil {
				return err
			}
			*(*map[string]float64)(ptr) = m
		case reflect.Bool:
			m, err := sd.decodeMapStringBool(d, format)
			if err != nil {
				return err
			}
			*(*map[string]bool)(ptr) = m
		case reflect.Interface:
			if field.elem.NumMethod() != 0 {
				return ErrUnsupportedType
			}
			// map[string]any - use the generic map decoder
			m, err := sd.decodeMapStringAny(d, format)
			if err != nil {
				return err
			}
			*(*map[string]any)(ptr) = m
		default:
			return sd.decodeGenericMap(d, ptr, field, format)
		}

	case reflect.Struct:
		return sd.decodeNestedStruct(d, ptr, field.typ, format)

	case reflect.Interface:
		return sd.decodeInterface(d, ptr, field)

	case reflect.Ptr:
		// Decode based on the pointed-to type
		switch field.elem.Kind() {
		case reflect.String:
			s, err := sd.decodeString(d, format)
			if err != nil {
				return err
			}
			*(**string)(ptr) = &s
		case reflect.Int:
			v, err := decodeInt(d, format)
			if err != nil {
				return err
			}
			val := int(v)
			*(**int)(ptr) = &val
		case reflect.Int64:
			v, err := decodeInt(d, format)
			if err != nil {
				return err
			}
			*(**int64)(ptr) = &v
		case reflect.Int32:
			v, err := decodeInt(d, format)
			if err != nil {
				return err
			}
			val := int32(v)
			*(**int32)(ptr) = &val
		case reflect.Int16:
			v, err := decodeInt(d, format)
			if err != nil {
				return err
			}
			val := int16(v)
			*(**int16)(ptr) = &val
		case reflect.Int8:
			v, err := decodeInt(d, format)
			if err != nil {
				return err
			}
			val := int8(v)
			*(**int8)(ptr) = &val
		case reflect.Uint:
			v, err := decodeUint(d, format)
			if err != nil {
				return err
			}
			val := uint(v)
			*(**uint)(ptr) = &val
		case reflect.Uint64:
			v, err := decodeUint(d, format)
			if err != nil {
				return err
			}
			*(**uint64)(ptr) = &v
		case reflect.Uint32:
			v, err := decodeUint(d, format)
			if err != nil {
				return err
			}
			val := uint32(v)
			*(**uint32)(ptr) = &val
		case reflect.Uint16:
			v, err := decodeUint(d, format)
			if err != nil {
				return err
			}
			val := uint16(v)
			*(**uint16)(ptr) = &val
		case reflect.Uint8:
			v, err := decodeUint(d, format)
			if err != nil {
				return err
			}
			val := uint8(v)
			*(**uint8)(ptr) = &val
		case reflect.Float64:
			v, err := decodeFloat(d, format)
			if err != nil {
				return err
			}
			*(**float64)(ptr) = &v
		case reflect.Float32:
			v, err := decodeFloat(d, format)
			if err != nil {
				return err
			}
			val := float32(v)
			*(**float32)(ptr) = &val
		case reflect.Bool:
			var val bool
			if format == formatTrue {
				val = true
			} else if format == formatFalse {
				val = false
			} else {
				return ErrTypeMismatch
			}
			*(**bool)(ptr) = &val
		default:
			return sd.decodeGenericPtr(d, ptr, field)
		}

	default:
		return ErrUnsupportedType
	}

	return nil
}

func (sd *StructDecoder[T]) decodeString(d *Decoder, format byte) (string, error) {
	// Inline string length parsing for performance
	var length int
	if isFixstr(format) {
		length = fixstrLen(format)
	} else {
		switch format {
		case formatStr8:
			n, err := d.readUint8()
			if err != nil {
				return "", err
			}
			length = int(n)
		case formatStr16:
			n, err := d.readUint16()
			if err != nil {
				return "", err
			}
			length = int(n)
		case formatStr32:
			n, err := d.readUint32()
			if err != nil {
				return "", err
			}
			length = int(n)
		default:
			return "", ErrTypeMismatch
		}
	}
	if err := d.validateStringLen(length); err != nil {
		return "", err
	}
	bytes, err := d.readBytes(length)
	if err != nil {
		return "", err
	}
	if sd.zeroCopy {
		// Zero-copy: string points into input buffer
		return unsafe.String(unsafe.SliceData(bytes), len(bytes)), nil
	}
	// Copy string for safety
	return string(bytes), nil
}

func (sd *StructDecoder[T]) decodeStringSlice(d *Decoder, format byte) ([]string, error) {
	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}

	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}

	result := make([]string, arrLen)
	for i := 0; i < arrLen; i++ {
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		result[i], err = sd.decodeString(d, f)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeInt64Slice(d *Decoder, format byte) ([]int64, error) {
	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}
	result := make([]int64, arrLen)
	for i := 0; i < arrLen; i++ {
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		result[i], err = d.decodeInt(f)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeIntSlice(d *Decoder, format byte) ([]int, error) {
	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}
	result := make([]int, arrLen)
	for i := 0; i < arrLen; i++ {
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		v, err := d.decodeInt(f)
		if err != nil {
			return nil, err
		}
		result[i] = int(v)
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeInt32Slice(d *Decoder, format byte) ([]int32, error) {
	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}
	result := make([]int32, arrLen)
	for i := 0; i < arrLen; i++ {
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		v, err := d.decodeInt(f)
		if err != nil {
			return nil, err
		}
		result[i] = int32(v)
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeInt16Slice(d *Decoder, format byte) ([]int16, error) {
	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}
	result := make([]int16, arrLen)
	for i := 0; i < arrLen; i++ {
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		v, err := d.decodeInt(f)
		if err != nil {
			return nil, err
		}
		result[i] = int16(v)
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeInt8Slice(d *Decoder, format byte) ([]int8, error) {
	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}
	result := make([]int8, arrLen)
	for i := 0; i < arrLen; i++ {
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		v, err := d.decodeInt(f)
		if err != nil {
			return nil, err
		}
		result[i] = int8(v)
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeUint64Slice(d *Decoder, format byte) ([]uint64, error) {
	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}
	result := make([]uint64, arrLen)
	for i := 0; i < arrLen; i++ {
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		result[i], err = d.decodeUint(f)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeUintSlice(d *Decoder, format byte) ([]uint, error) {
	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}
	result := make([]uint, arrLen)
	for i := 0; i < arrLen; i++ {
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		v, err := d.decodeUint(f)
		if err != nil {
			return nil, err
		}
		result[i] = uint(v)
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeUint32Slice(d *Decoder, format byte) ([]uint32, error) {
	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}
	result := make([]uint32, arrLen)
	for i := 0; i < arrLen; i++ {
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		v, err := d.decodeUint(f)
		if err != nil {
			return nil, err
		}
		result[i] = uint32(v)
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeUint16Slice(d *Decoder, format byte) ([]uint16, error) {
	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}
	result := make([]uint16, arrLen)
	for i := 0; i < arrLen; i++ {
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		v, err := d.decodeUint(f)
		if err != nil {
			return nil, err
		}
		result[i] = uint16(v)
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeFloat64Slice(d *Decoder, format byte) ([]float64, error) {
	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}
	result := make([]float64, arrLen)
	for i := 0; i < arrLen; i++ {
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		result[i], err = d.decodeFloat(f)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeFloat32Slice(d *Decoder, format byte) ([]float32, error) {
	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}
	result := make([]float32, arrLen)
	for i := 0; i < arrLen; i++ {
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		v, err := d.decodeFloat(f)
		if err != nil {
			return nil, err
		}
		result[i] = float32(v)
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeStringMap(d *Decoder, format byte) (map[string]string, error) {
	mapLen, err := d.parseMapLen(format)
	if err != nil {
		return nil, err
	}

	if err := d.validateMapLen(mapLen); err != nil {
		return nil, err
	}

	result := make(map[string]string, mapLen)
	for i := 0; i < mapLen; i++ {
		keyBytes, err := d.readStringBytes()
		if err != nil {
			return nil, err
		}
		var key string
		if sd.zeroCopy {
			key = unsafe.String(unsafe.SliceData(keyBytes), len(keyBytes))
		} else {
			key = string(keyBytes)
		}

		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		val, err := sd.decodeString(d, f)
		if err != nil {
			return nil, err
		}
		result[key] = val
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeMapStringInt(d *Decoder, format byte) (map[string]int, error) {
	mapLen, err := d.parseMapLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateMapLen(mapLen); err != nil {
		return nil, err
	}
	result := make(map[string]int, mapLen)
	for i := 0; i < mapLen; i++ {
		keyBytes, err := d.readStringBytes()
		if err != nil {
			return nil, err
		}
		var key string
		if sd.zeroCopy {
			key = unsafe.String(unsafe.SliceData(keyBytes), len(keyBytes))
		} else {
			key = string(keyBytes)
		}
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		val, err := d.decodeInt(f)
		if err != nil {
			return nil, err
		}
		result[key] = int(val)
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeMapStringInt64(d *Decoder, format byte) (map[string]int64, error) {
	mapLen, err := d.parseMapLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateMapLen(mapLen); err != nil {
		return nil, err
	}
	result := make(map[string]int64, mapLen)
	for i := 0; i < mapLen; i++ {
		keyBytes, err := d.readStringBytes()
		if err != nil {
			return nil, err
		}
		var key string
		if sd.zeroCopy {
			key = unsafe.String(unsafe.SliceData(keyBytes), len(keyBytes))
		} else {
			key = string(keyBytes)
		}
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		val, err := d.decodeInt(f)
		if err != nil {
			return nil, err
		}
		result[key] = val
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeMapStringInt32(d *Decoder, format byte) (map[string]int32, error) {
	mapLen, err := d.parseMapLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateMapLen(mapLen); err != nil {
		return nil, err
	}
	result := make(map[string]int32, mapLen)
	for i := 0; i < mapLen; i++ {
		keyBytes, err := d.readStringBytes()
		if err != nil {
			return nil, err
		}
		var key string
		if sd.zeroCopy {
			key = unsafe.String(unsafe.SliceData(keyBytes), len(keyBytes))
		} else {
			key = string(keyBytes)
		}
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		val, err := d.decodeInt(f)
		if err != nil {
			return nil, err
		}
		result[key] = int32(val)
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeMapStringUint64(d *Decoder, format byte) (map[string]uint64, error) {
	mapLen, err := d.parseMapLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateMapLen(mapLen); err != nil {
		return nil, err
	}
	result := make(map[string]uint64, mapLen)
	for i := 0; i < mapLen; i++ {
		keyBytes, err := d.readStringBytes()
		if err != nil {
			return nil, err
		}
		var key string
		if sd.zeroCopy {
			key = unsafe.String(unsafe.SliceData(keyBytes), len(keyBytes))
		} else {
			key = string(keyBytes)
		}
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		val, err := d.decodeUint(f)
		if err != nil {
			return nil, err
		}
		result[key] = val
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeMapStringUint32(d *Decoder, format byte) (map[string]uint32, error) {
	mapLen, err := d.parseMapLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateMapLen(mapLen); err != nil {
		return nil, err
	}
	result := make(map[string]uint32, mapLen)
	for i := 0; i < mapLen; i++ {
		keyBytes, err := d.readStringBytes()
		if err != nil {
			return nil, err
		}
		var key string
		if sd.zeroCopy {
			key = unsafe.String(unsafe.SliceData(keyBytes), len(keyBytes))
		} else {
			key = string(keyBytes)
		}
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		val, err := d.decodeUint(f)
		if err != nil {
			return nil, err
		}
		result[key] = uint32(val)
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeMapStringFloat64(d *Decoder, format byte) (map[string]float64, error) {
	mapLen, err := d.parseMapLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateMapLen(mapLen); err != nil {
		return nil, err
	}
	result := make(map[string]float64, mapLen)
	for i := 0; i < mapLen; i++ {
		keyBytes, err := d.readStringBytes()
		if err != nil {
			return nil, err
		}
		var key string
		if sd.zeroCopy {
			key = unsafe.String(unsafe.SliceData(keyBytes), len(keyBytes))
		} else {
			key = string(keyBytes)
		}
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		val, err := decodeFloat(d, f)
		if err != nil {
			return nil, err
		}
		result[key] = val
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeMapStringBool(d *Decoder, format byte) (map[string]bool, error) {
	mapLen, err := d.parseMapLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateMapLen(mapLen); err != nil {
		return nil, err
	}
	result := make(map[string]bool, mapLen)
	for i := 0; i < mapLen; i++ {
		keyBytes, err := d.readStringBytes()
		if err != nil {
			return nil, err
		}
		var key string
		if sd.zeroCopy {
			key = unsafe.String(unsafe.SliceData(keyBytes), len(keyBytes))
		} else {
			key = string(keyBytes)
		}
		f, err := d.readByte()
		if err != nil {
			return nil, err
		}
		if f == formatTrue {
			result[key] = true
		} else if f == formatFalse {
			result[key] = false
		} else {
			return nil, ErrTypeMismatch
		}
	}
	return result, nil
}

func (sd *StructDecoder[T]) decodeMapStringAny(d *Decoder, format byte) (map[string]any, error) {
	mapLen, err := d.parseMapLen(format)
	if err != nil {
		return nil, err
	}
	return decodeMapStringAnyWithLen(d, mapLen, sd.zeroCopy)
}

// Helper functions for decoding primitives
func decodeInt(d *Decoder, format byte) (int64, error) {
	if isPositiveFixint(format) {
		return int64(format), nil
	}
	if isNegativeFixint(format) {
		return int64(int8(format)), nil
	}
	switch format {
	case formatUint8:
		v, err := d.readUint8()
		return int64(v), err
	case formatUint16:
		v, err := d.readUint16()
		return int64(v), err
	case formatUint32:
		v, err := d.readUint32()
		return int64(v), err
	case formatUint64:
		v, err := d.readUint64()
		return int64(v), err
	case formatInt8:
		v, err := d.readInt8()
		return int64(v), err
	case formatInt16:
		v, err := d.readInt16()
		return int64(v), err
	case formatInt32:
		v, err := d.readInt32()
		return int64(v), err
	case formatInt64:
		return d.readInt64()
	default:
		return 0, ErrTypeMismatch
	}
}

func decodeUint(d *Decoder, format byte) (uint64, error) {
	if isPositiveFixint(format) {
		return uint64(format), nil
	}
	switch format {
	case formatUint8:
		v, err := d.readUint8()
		return uint64(v), err
	case formatUint16:
		v, err := d.readUint16()
		return uint64(v), err
	case formatUint32:
		v, err := d.readUint32()
		return uint64(v), err
	case formatUint64:
		return d.readUint64()
	default:
		return 0, ErrTypeMismatch
	}
}

func decodeFloat(d *Decoder, format byte) (float64, error) {
	if isPositiveFixint(format) {
		return float64(format), nil
	}
	if isNegativeFixint(format) {
		return float64(int8(format)), nil
	}
	switch format {
	case formatFloat32:
		v, err := d.readFloat32()
		return float64(v), err
	case formatFloat64:
		return d.readFloat64()
	case formatUint8:
		v, err := d.readUint8()
		return float64(v), err
	case formatUint16:
		v, err := d.readUint16()
		return float64(v), err
	case formatUint32:
		v, err := d.readUint32()
		return float64(v), err
	case formatUint64:
		v, err := d.readUint64()
		return float64(v), err
	case formatInt8:
		v, err := d.readInt8()
		return float64(v), err
	case formatInt16:
		v, err := d.readInt16()
		return float64(v), err
	case formatInt32:
		v, err := d.readInt32()
		return float64(v), err
	case formatInt64:
		v, err := d.readInt64()
		return float64(v), err
	default:
		return 0, ErrTypeMismatch
	}
}

func (sd *StructDecoder[T]) decodeBytes(d *Decoder, format byte) ([]byte, error) {
	var length int
	if isFixstr(format) {
		length = fixstrLen(format)
	} else {
		switch format {
		case formatStr8, formatBin8:
			n, err := d.readUint8()
			if err != nil {
				return nil, err
			}
			length = int(n)
		case formatStr16, formatBin16:
			n, err := d.readUint16()
			if err != nil {
				return nil, err
			}
			length = int(n)
		case formatStr32, formatBin32:
			n, err := d.readUint32()
			if err != nil {
				return nil, err
			}
			length = int(n)
		default:
			return nil, ErrTypeMismatch
		}
	}
	if err := d.validateBinaryLen(length); err != nil {
		return nil, err
	}
	bytes, err := d.readBytes(length)
	if err != nil {
		return nil, err
	}
	if sd.zeroCopy {
		// Zero-copy: slice points into input buffer
		return bytes, nil
	}
	// Copy for safety
	cp := make([]byte, length)
	copy(cp, bytes)
	return cp, nil
}

// Global decoder cache for common struct types
var structDecoderCache sync.Map
var structDecoderZeroCopyCache sync.Map

// GetStructDecoder returns a cached decoder for type T.
// Creates one if it doesn't exist.
//
// With zeroCopy false, decoded values own their memory and the input may be
// reused freely. This is the right choice unless profiling says otherwise.
//
// WARNING: with zeroCopy true, decoded strings (including map keys) and []byte
// values share memory with the input instead of being copied. While any of
// them is in use:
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
	var zero T
	key := reflect.TypeOf(zero)
	if zeroCopy {
		if dec, ok := structDecoderZeroCopyCache.Load(key); ok {
			return dec.(*StructDecoder[T])
		}
		dec := newStructDecoder[T]().ZeroCopy()
		structDecoderZeroCopyCache.Store(key, dec)
		return dec
	}
	if dec, ok := structDecoderCache.Load(key); ok {
		return dec.(*StructDecoder[T])
	}
	dec := newStructDecoder[T]()
	structDecoderCache.Store(key, dec)
	return dec
}
