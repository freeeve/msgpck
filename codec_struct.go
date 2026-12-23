package msgpck

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"unsafe"
)

// indexedFieldCount is the struct size from which fields that arrive out of
// order are found through a map instead of a scan.
const indexedFieldCount = 12

// codecField is one encoded field of a struct, or an embedded struct.
type codecField struct {
	name        string
	nameEncoded []byte // name with its msgpack string header
	offset      uintptr
	codec       *typeCodec
	omitempty   bool
	depth       int // levels of embedding between the struct and the field
	fast        fastKind
}

// fastKind marks the field types that are decoded without going through the
// field's codec function. The results are the same either way.
type fastKind uint8

const (
	fastNone fastKind = iota
	fastString
	fastInt64
	fastFloat64
	fastBool
)

// fastKindOf returns the fastKind for fields of type t.
func fastKindOf(t reflect.Type) fastKind {
	switch t.Kind() {
	case reflect.String:
		return fastString
	case reflect.Int64:
		return fastInt64
	case reflect.Int:
		if t.Size() == 8 {
			return fastInt64
		}
	case reflect.Float64:
		return fastFloat64
	case reflect.Bool:
		return fastBool
	}
	return fastNone
}

// decode reads the next value into the field at p.
func (f *codecField) decode(d *Decoder, p unsafe.Pointer) error {
	switch f.fast {
	case fastString:
		v, err := d.stringValue()
		if err != nil {
			return err
		}
		*(*string)(p) = v
	case fastInt64:
		v, err := d.intValue(math.MinInt64, math.MaxInt64)
		if err != nil {
			return err
		}
		*(*int64)(p) = v
	case fastFloat64:
		v, err := d.floatValue()
		if err != nil {
			return err
		}
		*(*float64)(p) = v
	case fastBool:
		if d.pos >= len(d.data) || d.data[d.pos]|1 != formatTrue {
			return f.codec.dec(d, p)
		}
		*(*bool)(p) = d.data[d.pos] == formatTrue
		d.pos++
	default:
		return f.codec.dec(d, p)
	}
	return nil
}

// structCodec holds what is needed to encode and decode one struct type.
type structCodec struct {
	typ      reflect.Type
	fields   []codecField
	index    map[string]int // field positions by name; nil for small structs
	embedded []codecField   // embedded structs, by Go type name
	anyOmit  bool
	sizeHint int
}

// structCodec builds the codec for struct type t.
func (b *codecBuilder) structCodec(c *typeCodec, t reflect.Type) {
	sc := &structCodec{typ: t}
	sc.fields = dedupeFields(b.collectFields(t, 0, 0, &sc.embedded))
	sc.sizeHint = 5
	for i := range sc.fields {
		sc.anyOmit = sc.anyOmit || sc.fields[i].omitempty
		sc.sizeHint += len(sc.fields[i].nameEncoded) + 9
	}
	if len(sc.fields) >= indexedFieldCount {
		sc.index = make(map[string]int, len(sc.fields))
		for i := range sc.fields {
			sc.index[sc.fields[i].name] = i
		}
	}
	c.enc = sc.encode
	c.dec = sc.decode
	c.empty = func(unsafe.Pointer) bool { return false }
}

// collectFields lists the exported fields of t, which starts base bytes into
// the outermost struct. Fields of embedded structs are listed in place of the
// embedded field, as encoding/json does, unless the tag names the field. That
// includes embedded structs whose type is unexported.
// Embedded structs found directly in the outermost struct are also recorded
// in embedded.
func (b *codecBuilder) collectFields(t reflect.Type, base uintptr, depth int, embedded *[]codecField) []codecField {
	var fields []codecField
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("msgpack")
		if tag == "-" {
			continue
		}
		name, opts := parseTag(tag)
		flatten := f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct && f.Type != timeType && f.Type != extType
		if !f.IsExported() && !flatten {
			continue
		}
		if flatten {
			if depth == 0 {
				*embedded = append(*embedded, codecField{name: f.Name, offset: base + f.Offset, codec: b.get(f.Type)})
			}
			fields = append(fields, b.collectFields(f.Type, base+f.Offset, depth+1, embedded)...)
			continue
		}
		if name == "" {
			name = f.Name
		}
		fields = append(fields, codecField{
			name:        name,
			nameEncoded: preEncodeString(name),
			offset:      base + f.Offset,
			codec:       b.get(f.Type),
			omitempty:   strings.Contains(opts, "omitempty"),
			depth:       depth,
			fast:        fastKindOf(f.Type),
		})
	}
	return fields
}

// dedupeFields keeps one field per name: the least deeply embedded, and among
// equals the first declared.
func dedupeFields(fields []codecField) []codecField {
	best := make(map[string]int, len(fields))
	for i, f := range fields {
		if j, ok := best[f.name]; !ok || f.depth < fields[j].depth {
			best[f.name] = i
		}
	}
	kept := fields[:0]
	for i, f := range fields {
		if best[f.name] == i {
			kept = append(kept, f)
		}
	}
	return kept
}

// preEncodeString returns the msgpack encoding of s.
func preEncodeString(s string) []byte {
	e := NewEncoder(len(s) + 5)
	e.EncodeString(s)
	return e.buf
}

// encode writes the struct at p as a map of field names to values.
func (sc *structCodec) encode(e *Encoder, p unsafe.Pointer) error {
	count := len(sc.fields)
	if sc.anyOmit {
		for i := range sc.fields {
			if f := &sc.fields[i]; f.omitempty && f.codec.empty(unsafe.Add(p, f.offset)) {
				count--
			}
		}
	}
	e.buf = slices.Grow(e.buf, sc.sizeHint)
	e.EncodeMapHeader(count)
	for i := range sc.fields {
		f := &sc.fields[i]
		fp := unsafe.Add(p, f.offset)
		if f.omitempty && f.codec.empty(fp) {
			continue
		}
		e.buf = append(e.buf, f.nameEncoded...)
		if err := f.codec.enc(e, fp); err != nil {
			return err
		}
	}
	return nil
}

// decode reads a map into the struct at p. Fields missing from the input keep
// their current values.
func (sc *structCodec) decode(d *Decoder, p unsafe.Pointer) error {
	n, isNil, err := d.mapStart()
	if err != nil {
		return err
	}
	if isNil {
		reflect.NewAt(sc.typ, p).Elem().SetZero()
		return nil
	}
	err = sc.decodeFields(d, p, n)
	d.leaveContainer()
	return err
}

// decodeFields reads n key-value pairs. Keys that are not strings and keys
// that name no field are skipped along with their values. Input usually lists
// fields in declaration order, so the field after the previous match is tried
// first, and short string keys and values are read inline.
func (sc *structCodec) decodeFields(d *Decoder, p unsafe.Pointer, n int) error {
	next := 0
	for i := 0; i < n; i++ {
		key, ok := d.fixstr()
		if !ok {
			format, err := d.peekByte()
			if err != nil {
				return err
			}
			if !isStrFormat(format) {
				if err := d.skipValues(2); err != nil {
					return err
				}
				continue
			}
			if key, err = d.readStringBytes(); err != nil {
				return err
			}
		}
		var err error
		var f *codecField
		if next < len(sc.fields) && sc.fields[next].name == string(key) {
			f = &sc.fields[next]
			next++
		} else {
			f = sc.match(key, &next)
		}
		if f != nil {
			fp := unsafe.Add(p, f.offset)
			if f.fast == fastString {
				if b, ok := d.fixstr(); ok {
					*(*string)(fp) = bytesToString(b, d.zeroCopy)
					continue
				}
			}
			err = f.decode(d, fp)
		} else if f := sc.matchEmbedded(d, key); f != nil {
			err = f.codec.dec(d, unsafe.Add(p, f.offset))
		} else {
			err = d.skipValues(1)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// match returns the field named key, or nil, when the field is not the one
// that follows the previous match, which decodeFields checks itself. next
// receives the position after the match.
func (sc *structCodec) match(key []byte, next *int) *codecField {
	if sc.index != nil {
		i, ok := sc.index[string(key)]
		if !ok {
			return nil
		}
		*next = i + 1
		return &sc.fields[i]
	}
	for i := range sc.fields {
		if sc.fields[i].name == string(key) {
			*next = i + 1
			return &sc.fields[i]
		}
	}
	return nil
}

// matchEmbedded returns the embedded struct whose type is named key when the
// next value is a map. Struct encoders before v0.4.0 wrote embedded structs
// that way, and such data must stay readable.
func (sc *structCodec) matchEmbedded(d *Decoder, key []byte) *codecField {
	for i := range sc.embedded {
		if sc.embedded[i].name != string(key) {
			continue
		}
		if format, err := d.peekByte(); err == nil && (isFixmap(format) || format == formatMap16 || format == formatMap32) {
			return &sc.embedded[i]
		}
	}
	return nil
}
