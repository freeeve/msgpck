package msgpck

import (
	"math"
	"time"
	"unsafe"
)

type signedInt interface {
	int | int8 | int16 | int32 | int64
}

type unsignedInt interface {
	uint | uint8 | uint16 | uint32 | uint64
}

// intLimits returns the range of E.
func intLimits[E signedInt]() (lo, hi int64) {
	hi = int64(1)<<(unsafe.Sizeof(E(0))*8-1) - 1
	return -hi - 1, hi
}

// uintLimit returns the largest value of E.
func uintLimit[E unsignedInt]() uint64 {
	return math.MaxUint64 >> (64 - unsafe.Sizeof(E(0))*8)
}

// boolCodec handles bool and types based on it.
func boolCodec(c *typeCodec) {
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		e.EncodeBool(*(*bool)(p))
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		format, err := d.readByte()
		if err != nil {
			return err
		}
		switch format {
		case formatTrue:
			*(*bool)(p) = true
		case formatFalse, formatNil:
			*(*bool)(p) = false
		default:
			return ErrTypeMismatch
		}
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return !*(*bool)(p) }
}

// intCodec handles the signed integer type E and types based on it.
func intCodec[E signedInt](c *typeCodec) {
	lo, hi := intLimits[E]()
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		e.EncodeInt(int64(*(*E)(p)))
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		v, err := d.intValue(lo, hi)
		if err != nil {
			return err
		}
		*(*E)(p) = E(v)
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return *(*E)(p) == 0 }
}

// uintCodec handles the unsigned integer type E and types based on it.
func uintCodec[E unsignedInt](c *typeCodec) {
	limit := uintLimit[E]()
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		e.EncodeUint(uint64(*(*E)(p)))
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		v, err := d.uintValue(limit)
		if err != nil {
			return err
		}
		*(*E)(p) = E(v)
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return *(*E)(p) == 0 }
}

// float32Value decodes a number that must fit a float32.
func (d *Decoder) float32Value() (float32, error) {
	v, err := d.floatValue()
	if err != nil {
		return 0, err
	}
	if math.Abs(v) > math.MaxFloat32 && !math.IsInf(v, 0) {
		return 0, ErrOverflow
	}
	return float32(v), nil
}

// float32Codec handles float32 and types based on it.
func float32Codec(c *typeCodec) {
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		e.EncodeFloat32(*(*float32)(p))
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		v, err := d.float32Value()
		if err != nil {
			return err
		}
		*(*float32)(p) = v
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return *(*float32)(p) == 0 }
}

// float64Codec handles float64 and types based on it.
func float64Codec(c *typeCodec) {
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		e.EncodeFloat64(*(*float64)(p))
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		v, err := d.floatValue()
		if err != nil {
			return err
		}
		*(*float64)(p) = v
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return *(*float64)(p) == 0 }
}

// stringCodec handles string and types based on it.
func stringCodec(c *typeCodec) {
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		e.EncodeString(*(*string)(p))
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		s, err := d.stringValue()
		if err != nil {
			return err
		}
		*(*string)(p) = s
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return *(*string)(p) == "" }
}

// bytesCodec handles []byte, written as binary and read from binary or
// string data.
func bytesCodec(c *typeCodec) {
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		if b := *(*[]byte)(p); b != nil {
			e.EncodeBinary(b)
		} else {
			e.EncodeNil()
		}
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		format, err := d.readByte()
		if err != nil {
			return err
		}
		if format == formatNil {
			*(*[]byte)(p) = nil
			return nil
		}
		b, err := d.strOrBinBytes(format)
		if err != nil {
			return err
		}
		if !d.zeroCopy {
			b = append([]byte{}, b...)
		}
		*(*[]byte)(p) = b
		return nil
	}
	c.empty = func(p unsafe.Pointer) bool { return len(*(*[]byte)(p)) == 0 }
}

// timeCodec handles time.Time as the msgpack timestamp extension.
func timeCodec(c *typeCodec) {
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		e.EncodeTimestamp(*(*time.Time)(p))
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		format, err := d.peekByte()
		if err != nil {
			return err
		}
		if format == formatNil {
			d.pos++
			*(*time.Time)(p) = time.Time{}
			return nil
		}
		t, err := d.DecodeTimestamp()
		if err != nil {
			return err
		}
		*(*time.Time)(p) = t
		return nil
	}
	c.empty = func(unsafe.Pointer) bool { return false }
}

// extCodec handles Ext as msgpack extension data.
func extCodec(c *typeCodec) {
	c.enc = func(e *Encoder, p unsafe.Pointer) error {
		ext := (*Ext)(p)
		e.EncodeExt(ext.Type, ext.Data)
		return nil
	}
	c.dec = func(d *Decoder, p unsafe.Pointer) error {
		format, err := d.readByte()
		if err != nil {
			return err
		}
		if format == formatNil {
			*(*Ext)(p) = Ext{}
			return nil
		}
		ext, err := d.readExt(format, d.zeroCopy)
		if err != nil {
			return err
		}
		*(*Ext)(p) = ext
		return nil
	}
	c.empty = func(unsafe.Pointer) bool { return false }
}
