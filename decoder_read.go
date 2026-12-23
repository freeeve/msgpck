package msgpck

import "encoding/binary"

// intValue decodes the next value as an integer within [lo, hi]. Nil decodes
// to zero.
func (d *Decoder) intValue(lo, hi int64) (int64, error) {
	if d.pos < len(d.data) {
		if v := int64(d.data[d.pos]); v <= 0x7f && v <= hi {
			d.pos++
			return v, nil
		}
	}
	format, err := d.readByte()
	if err != nil || format == formatNil {
		return 0, err
	}
	v, err := d.decodeInt(format)
	if err != nil {
		return 0, err
	}
	if v < lo || v > hi {
		return 0, ErrOverflow
	}
	return v, nil
}

// uintValue decodes the next value as an unsigned integer no larger than
// limit. Nil decodes to zero. Small values in the fixint, uint8 and uint16
// formats are read without the general format switch.
func (d *Decoder) uintValue(limit uint64) (uint64, error) {
	if d.pos < len(d.data) {
		if v := uint64(d.data[d.pos]); v <= 0x7f && v <= limit {
			d.pos++
			return v, nil
		}
	}
	if p := d.pos; len(d.data)-p >= 3 {
		var v uint64
		size := 0
		switch d.data[p] {
		case formatUint8:
			v, size = uint64(d.data[p+1]), 2
		case formatUint16:
			v, size = uint64(binary.BigEndian.Uint16(d.data[p+1:])), 3
		}
		if size != 0 && v <= limit {
			d.pos = p + size
			return v, nil
		}
	}
	format, err := d.readByte()
	if err != nil || format == formatNil {
		return 0, err
	}
	v, err := d.decodeUint(format)
	if err != nil {
		return 0, err
	}
	if v > limit {
		return 0, ErrOverflow
	}
	return v, nil
}

// floatValue decodes the next value, a float or an integer, as a float64. Nil
// decodes to zero.
func (d *Decoder) floatValue() (float64, error) {
	format, err := d.readByte()
	if err != nil || format == formatNil {
		return 0, err
	}
	return d.decodeFloat(format)
}

// stringValue decodes the next value as a string. Nil decodes to "". The
// result shares memory with the input only in zero-copy mode.
func (d *Decoder) stringValue() (string, error) {
	if b, ok := d.fixstrBytes(); ok {
		return bytesToString(b, d.zeroCopy), nil
	}
	format, err := d.readByte()
	if err != nil || format == formatNil {
		return "", err
	}
	b, err := d.strOrBinBytes(format)
	if err != nil {
		return "", err
	}
	return bytesToString(b, d.zeroCopy), nil
}

// strOrBinBytes returns the bytes of the string or binary value that starts
// with the given format byte. The result shares memory with the input.
func (d *Decoder) strOrBinBytes(format byte) ([]byte, error) {
	length, err := d.parseStringLen(format)
	switch err {
	case nil:
		err = d.validateStringLen(length)
	case ErrTypeMismatch:
		if length, err = d.parseBinaryLen(format); err == nil {
			err = d.validateBinaryLen(length)
		}
	}
	if err != nil {
		return nil, err
	}
	return d.readBytes(length)
}

// arrayStart reads an array header, checks its length and enters the
// container, which the caller leaves with leaveContainer. For a nil value it
// reports isNil and enters nothing.
func (d *Decoder) arrayStart() (n int, isNil bool, err error) {
	format, err := d.readByte()
	if err != nil || format == formatNil {
		return 0, err == nil, err
	}
	if n, err = d.parseArrayLen(format); err != nil {
		return 0, false, err
	}
	if err = d.validateArrayLen(n); err != nil {
		return 0, false, err
	}
	return n, false, d.enterContainer()
}

// mapStart is arrayStart for maps.
func (d *Decoder) mapStart() (n int, isNil bool, err error) {
	format, err := d.readByte()
	if err != nil || format == formatNil {
		return 0, err == nil, err
	}
	if n, err = d.parseMapLen(format); err != nil {
		return 0, false, err
	}
	if err = d.validateMapLen(n); err != nil {
		return 0, false, err
	}
	return n, false, d.enterContainer()
}

// skipValues reads and discards the next n values.
func (d *Decoder) skipValues(n int) error {
	for ; n > 0; n-- {
		if _, err := d.Decode(); err != nil {
			return err
		}
	}
	return nil
}

// isStrFormat reports whether format starts a string.
func isStrFormat(format byte) bool {
	return isFixstr(format) || format == formatStr8 || format == formatStr16 || format == formatStr32
}

// fixstrBytes reads the next value if it is a complete string of at most 255
// bytes (the fixstr and str8 formats), the most common case, and reports
// whether it did. The result shares memory with the input.
func (d *Decoder) fixstrBytes() ([]byte, bool) {
	if d.pos+1 >= len(d.data) {
		return nil, false
	}
	format := d.data[d.pos]
	start, n := d.pos+1, fixstrLen(format)
	if format == formatStr8 {
		start, n = d.pos+2, int(d.data[d.pos+1])
	} else if !isFixstr(format) {
		return nil, false
	}
	end := start + n
	if end > len(d.data) || n > d.cfg.MaxStringLen {
		return nil, false
	}
	d.pos = end
	return d.data[start:end], true
}

// fixstr is the part of fixstrBytes that is small enough to be inlined into
// the struct field loop: it reads a string of at most 31 bytes.
func (d *Decoder) fixstr() ([]byte, bool) {
	if d.pos < len(d.data) {
		n := int(d.data[d.pos]) - int(fixstrPrefix)
		if end := d.pos + 1 + n; uint(n) <= 31 && end <= len(d.data) && n <= d.cfg.MaxStringLen {
			b := d.data[d.pos+1 : end]
			d.pos = end
			return b, true
		}
	}
	return nil, false
}
