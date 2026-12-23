package msgpck

import (
	"math"
	"unsafe"
)

// bytesToString converts bytes to string based on zeroCopy flag.
func bytesToString(b []byte, zeroCopy bool) string {
	if zeroCopy {
		return unsafe.String(unsafe.SliceData(b), len(b))
	}
	return string(b)
}

// decodeAnyValue decodes the next value into the Go type that represents it:
// nil, bool, int64 (uint64 only above the int64 range), float64, string,
// []byte, []any, map[string]any, time.Time for timestamps and Ext for other
// extensions. With zeroCopy, strings, bytes and extension data share memory
// with the input.
func decodeAnyValue(d *Decoder, zeroCopy bool) (any, error) {
	format, err := d.readByte()
	if err != nil {
		return nil, err
	}
	if isPositiveFixint(format) {
		return int64(format), nil
	}
	if isNegativeFixint(format) {
		return int64(int8(format)), nil
	}
	if isFixmap(format) {
		return decodeMapStringAnyWithLen(d, fixmapLen(format), zeroCopy)
	}
	if isFixarray(format) {
		return decodeArrayAnyWithLen(d, fixarrayLen(format), zeroCopy)
	}
	if isFixstr(format) {
		return decodeStringWithLen(d, fixstrLen(format), zeroCopy)
	}

	switch format {
	case formatNil:
		return nil, nil
	case formatFalse:
		return false, nil
	case formatTrue:
		return true, nil
	case formatUint8, formatUint16, formatUint32, formatUint64:
		return decodeAnyUint(d, format)
	case formatInt8, formatInt16, formatInt32, formatInt64:
		v, err := d.decodeInt(format)
		return v, err
	case formatFloat32:
		v, err := d.readFloat32()
		return float64(v), err
	case formatFloat64:
		return d.readFloat64()
	case formatStr8, formatStr16, formatStr32:
		length, err := d.parseStringLenSwitch(format)
		if err != nil {
			return "", err
		}
		return decodeStringWithLen(d, length, zeroCopy)
	case formatBin8, formatBin16, formatBin32:
		length, err := d.parseBinaryLen(format)
		if err != nil {
			return nil, err
		}
		return decodeBinaryWithLen(d, length, zeroCopy)
	case formatArray16, formatArray32:
		length, err := d.parseArrayLenSwitch(format)
		if err != nil {
			return nil, err
		}
		return decodeArrayAnyWithLen(d, length, zeroCopy)
	case formatMap16, formatMap32:
		length, err := d.parseMapLenSwitch(format)
		if err != nil {
			return nil, err
		}
		return decodeMapStringAnyWithLen(d, length, zeroCopy)
	case formatFixExt1, formatFixExt2, formatFixExt4, formatFixExt8, formatFixExt16, formatExt8, formatExt16, formatExt32:
		return decodeAnyExt(d, format, zeroCopy)
	default:
		return nil, ErrInvalidFormat
	}
}

// decodeAnyUint decodes an unsigned format to int64, or to uint64 when the
// value is above the int64 range.
func decodeAnyUint(d *Decoder, format byte) (any, error) {
	v, err := d.decodeUint(format)
	if err != nil {
		return nil, err
	}
	if v > math.MaxInt64 {
		return v, nil
	}
	return int64(v), nil
}

// decodeAnyExt decodes an extension to time.Time if it is a timestamp, and to
// Ext otherwise.
func decodeAnyExt(d *Decoder, format byte, zeroCopy bool) (any, error) {
	ext, err := d.readExt(format, true)
	if err != nil {
		return nil, err
	}
	if t, err := ExtToTimestamp(ext); err == nil {
		return t, nil
	}
	if !zeroCopy {
		ext.Data = append([]byte{}, ext.Data...)
	}
	return ext, nil
}

// readExt reads the extension that starts with the given format byte. Its
// data shares memory with the input unless zeroCopy is false.
func (d *Decoder) readExt(format byte, zeroCopy bool) (Ext, error) {
	var length int
	switch format {
	case formatFixExt1:
		length = 1
	case formatFixExt2:
		length = 2
	case formatFixExt4:
		length = 4
	case formatFixExt8:
		length = 8
	case formatFixExt16:
		length = 16
	case formatExt8:
		n, err := d.readUint8()
		if err != nil {
			return Ext{}, err
		}
		length = int(n)
	case formatExt16:
		n, err := d.readUint16()
		if err != nil {
			return Ext{}, err
		}
		length = int(n)
	case formatExt32:
		n, err := d.readUint32()
		if err != nil {
			return Ext{}, err
		}
		length = int(n)
	default:
		return Ext{}, ErrTypeMismatch
	}
	v, err := d.decodeExt(length)
	if err != nil {
		return Ext{}, err
	}
	if !zeroCopy {
		v.Ext.Data = append([]byte{}, v.Ext.Data...)
	}
	return v.Ext, nil
}

// decodeStringWithLen reads a string of the given length.
func decodeStringWithLen(d *Decoder, length int, zeroCopy bool) (string, error) {
	if err := d.validateStringLen(length); err != nil {
		return "", err
	}
	bytes, err := d.readBytes(length)
	if err != nil {
		return "", err
	}
	return bytesToString(bytes, zeroCopy), nil
}

// decodeBinaryWithLen reads binary data of the given length.
func decodeBinaryWithLen(d *Decoder, length int, zeroCopy bool) ([]byte, error) {
	if err := d.validateBinaryLen(length); err != nil {
		return nil, err
	}
	bytes, err := d.readBytes(length)
	if err != nil {
		return nil, err
	}
	if zeroCopy {
		return bytes, nil
	}
	return append([]byte{}, bytes...), nil
}

// decodeArrayAnyWithLen reads an array of the given length into []any.
func decodeArrayAnyWithLen(d *Decoder, length int, zeroCopy bool) ([]any, error) {
	if err := d.validateArrayLen(length); err != nil {
		return nil, err
	}
	if err := d.enterContainer(); err != nil {
		return nil, err
	}
	defer d.leaveContainer()

	arr := make([]any, length)
	for i := 0; i < length; i++ {
		v, err := decodeAnyValue(d, zeroCopy)
		if err != nil {
			return nil, err
		}
		arr[i] = v
	}
	return arr, nil
}

// decodeMapStringAnyWithLen reads a map of the given length into map[string]any.
func decodeMapStringAnyWithLen(d *Decoder, length int, zeroCopy bool) (map[string]any, error) {
	if err := d.validateMapLen(length); err != nil {
		return nil, err
	}
	if err := d.enterContainer(); err != nil {
		return nil, err
	}
	defer d.leaveContainer()

	m := make(map[string]any, length)
	if err := fillMapStringAny(d, m, length, zeroCopy); err != nil {
		return nil, err
	}
	return m, nil
}

// fillMapStringAny reads length entries into m. A key that is not a string
// is reported as ErrInvalidFormat, because map[string]any cannot hold it.
func fillMapStringAny(d *Decoder, m map[string]any, length int, zeroCopy bool) error {
	for i := 0; i < length; i++ {
		keyBytes, err := d.readStringBytes()
		if err == ErrTypeMismatch {
			return ErrInvalidFormat
		}
		if err != nil {
			return err
		}
		val, err := decodeAnyValue(d, zeroCopy)
		if err != nil {
			return err
		}
		m[bytesToString(keyBytes, zeroCopy)] = val
	}
	return nil
}
