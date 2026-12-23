package msgpck

import (
	"reflect"
	"sync"
	"unsafe"
)

// nestedFieldMapCache caches nested struct field maps, keyed by reflect.Type.
var nestedFieldMapCache sync.Map

// getNestedFieldMap returns a cached field map for the given struct type.
func getNestedFieldMap(structType reflect.Type) map[string]*structField {
	if cached, ok := nestedFieldMapCache.Load(structType); ok {
		return cached.(map[string]*structField)
	}
	fieldMap := make(map[string]*structField, structType.NumField())
	addNestedFields(fieldMap, structType, 0)
	nestedFieldMapCache.Store(structType, fieldMap)
	return fieldMap
}

// addNestedFields registers the exported fields of t, located base bytes into
// the outermost struct. Fields of embedded structs are promoted, matching how
// Encoder.Encode flattens them; a field declared directly on t wins over a
// promoted field of the same name.
func addNestedFields(fieldMap map[string]*structField, t reflect.Type, base uintptr) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name := parseStructTagName(f.Tag.Get("msgpack"), f.Name)
		if name == "-" {
			continue
		}
		if _, exists := fieldMap[name]; !exists {
			sf := newStructField(name, base+f.Offset, f.Type)
			fieldMap[name] = &sf
		}
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.IsExported() && f.Anonymous && f.Type.Kind() == reflect.Struct && f.Tag.Get("msgpack") != "-" {
			addNestedFields(fieldMap, f.Type, base+f.Offset)
		}
	}
}

// decodeNestedStruct decodes a msgpack map into the struct of type structType at ptr.
func (sd *StructDecoder[T]) decodeNestedStruct(d *Decoder, ptr unsafe.Pointer, structType reflect.Type, format byte) error {
	mapLen, err := d.parseMapLen(format)
	if err != nil {
		return err
	}
	if err := d.validateMapLen(mapLen); err != nil {
		return err
	}
	if err := d.enterContainer(); err != nil {
		return err
	}
	defer d.leaveContainer()

	fieldMap := getNestedFieldMap(structType)
	for i := 0; i < mapLen; i++ {
		keyBytes, err := d.readStringBytes()
		if err != nil {
			return err
		}
		field, ok := fieldMap[unsafe.String(unsafe.SliceData(keyBytes), len(keyBytes))]
		if !ok {
			if _, err := d.Decode(); err != nil {
				return err
			}
			continue
		}
		if err := sd.decodeField(d, unsafe.Add(ptr, field.offset), field); err != nil {
			return err
		}
	}
	return nil
}

// decodeGenericSlice decodes a msgpack array into a slice of any decodable
// element type, such as structs, pointers, maps or other slices.
func (sd *StructDecoder[T]) decodeGenericSlice(d *Decoder, ptr unsafe.Pointer, field *structField, format byte) error {
	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return err
	}
	if err := d.enterContainer(); err != nil {
		return err
	}
	defer d.leaveContainer()

	slice := reflect.MakeSlice(field.typ, arrLen, arrLen)
	if arrLen > 0 {
		elem := newStructField("", 0, field.elem)
		base := slice.UnsafePointer()
		size := field.elem.Size()
		for i := 0; i < arrLen; i++ {
			if err := sd.decodeField(d, unsafe.Add(base, uintptr(i)*size), &elem); err != nil {
				return err
			}
		}
	}
	reflect.NewAt(field.typ, ptr).Elem().Set(slice)
	return nil
}

// decodeGenericArray decodes a msgpack array into a fixed-size Go array.
// Extra input elements are skipped; missing ones leave the array untouched.
func (sd *StructDecoder[T]) decodeGenericArray(d *Decoder, ptr unsafe.Pointer, field *structField, format byte) error {
	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return err
	}
	if err := d.enterContainer(); err != nil {
		return err
	}
	defer d.leaveContainer()

	elem := newStructField("", 0, field.elem)
	size := field.elem.Size()
	for i := 0; i < arrLen; i++ {
		if i >= field.typ.Len() {
			if _, err := d.Decode(); err != nil {
				return err
			}
			continue
		}
		if err := sd.decodeField(d, unsafe.Add(ptr, uintptr(i)*size), &elem); err != nil {
			return err
		}
	}
	return nil
}

// decodeGenericMap decodes a msgpack map into a Go map with any decodable key
// and value types.
func (sd *StructDecoder[T]) decodeGenericMap(d *Decoder, ptr unsafe.Pointer, field *structField, format byte) error {
	mapLen, err := d.parseMapLen(format)
	if err != nil {
		return err
	}
	if err := d.validateMapLen(mapLen); err != nil {
		return err
	}
	if err := d.enterContainer(); err != nil {
		return err
	}
	defer d.leaveContainer()

	keyType := field.typ.Key()
	keyField := newStructField("", 0, keyType)
	elemField := newStructField("", 0, field.elem)
	key := reflect.New(keyType)
	val := reflect.New(field.elem)
	result := reflect.MakeMapWithSize(field.typ, mapLen)
	for i := 0; i < mapLen; i++ {
		key.Elem().SetZero()
		val.Elem().SetZero()
		if err := sd.decodeField(d, key.UnsafePointer(), &keyField); err != nil {
			return err
		}
		if !key.Elem().Comparable() {
			return ErrTypeMismatch
		}
		if err := sd.decodeField(d, val.UnsafePointer(), &elemField); err != nil {
			return err
		}
		result.SetMapIndex(key.Elem(), val.Elem())
	}
	reflect.NewAt(field.typ, ptr).Elem().Set(result)
	return nil
}

// decodeGenericPtr allocates a value of the pointed-to type and decodes into it.
// The format byte must already have been consumed.
func (sd *StructDecoder[T]) decodeGenericPtr(d *Decoder, ptr unsafe.Pointer, field *structField) error {
	d.pos--
	target := reflect.New(field.elem)
	elem := newStructField("", 0, field.elem)
	if err := sd.decodeField(d, target.UnsafePointer(), &elem); err != nil {
		return err
	}
	reflect.NewAt(field.typ, ptr).Elem().Set(target)
	return nil
}

// decodeInterface decodes any msgpack value into an empty interface field.
// The format byte must already have been consumed.
func (sd *StructDecoder[T]) decodeInterface(d *Decoder, ptr unsafe.Pointer, field *structField) error {
	if field.typ.NumMethod() != 0 {
		return ErrUnsupportedType
	}
	d.pos--
	v, err := decodeAnyValue(d, sd.zeroCopy)
	if err != nil {
		return err
	}
	*(*any)(ptr) = v
	return nil
}
