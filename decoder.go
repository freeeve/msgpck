package msgpck

import (
	"encoding/binary"
	"math"
)

// Decoder reads MessagePack data from a byte slice.
// Decode and DecodeAny return values that share memory with that slice, so it
// must not be modified while they are in use; see [GetStructDecoder] for details.
type Decoder struct {
	data    []byte
	pos     int
	cfg     Config
	depth   int
	claimed int // values declared by all container headers read so far
}

// NewDecoder creates a new Decoder for the given data with default config
func NewDecoder(data []byte) *Decoder {
	return &Decoder{
		data: data,
		cfg:  DefaultConfig(),
	}
}

// NewDecoderWithConfig creates a new Decoder with custom config
func NewDecoderWithConfig(data []byte, cfg Config) *Decoder {
	return &Decoder{
		data: data,
		cfg:  cfg,
	}
}

// Reset resets the decoder to decode new data
func (d *Decoder) Reset(data []byte) {
	d.data = data
	d.pos = 0
	d.depth = 0
	d.claimed = 0
}

// Remaining returns the number of unread bytes
func (d *Decoder) Remaining() int {
	return len(d.data) - d.pos
}

// Position returns the current position in the data
func (d *Decoder) Position() int {
	return d.pos
}

// hasBytes returns true if there are at least n bytes remaining
func (d *Decoder) hasBytes(n int) bool {
	return d.pos+n <= len(d.data)
}

// readByte reads a single byte
func (d *Decoder) readByte() (byte, error) {
	if d.pos >= len(d.data) {
		return 0, ErrUnexpectedEOF
	}
	b := d.data[d.pos]
	d.pos++
	return b, nil
}

// peekByte returns the next byte without consuming it
func (d *Decoder) peekByte() (byte, error) {
	if d.pos >= len(d.data) {
		return 0, ErrUnexpectedEOF
	}
	return d.data[d.pos], nil
}

// readBytes reads n bytes and returns a slice into the source
func (d *Decoder) readBytes(n int) ([]byte, error) {
	if !d.hasBytes(n) {
		return nil, ErrUnexpectedEOF
	}
	b := d.data[d.pos : d.pos+n]
	d.pos += n
	return b, nil
}

// readUint8 reads a uint8
func (d *Decoder) readUint8() (uint8, error) {
	b, err := d.readByte()
	return b, err
}

// readUint16 reads a big-endian uint16
func (d *Decoder) readUint16() (uint16, error) {
	if !d.hasBytes(2) {
		return 0, ErrUnexpectedEOF
	}
	v := binary.BigEndian.Uint16(d.data[d.pos:])
	d.pos += 2
	return v, nil
}

// readUint32 reads a big-endian uint32
func (d *Decoder) readUint32() (uint32, error) {
	if !d.hasBytes(4) {
		return 0, ErrUnexpectedEOF
	}
	v := binary.BigEndian.Uint32(d.data[d.pos:])
	d.pos += 4
	return v, nil
}

// readUint64 reads a big-endian uint64
func (d *Decoder) readUint64() (uint64, error) {
	if !d.hasBytes(8) {
		return 0, ErrUnexpectedEOF
	}
	v := binary.BigEndian.Uint64(d.data[d.pos:])
	d.pos += 8
	return v, nil
}

// readInt8 reads an int8
func (d *Decoder) readInt8() (int8, error) {
	b, err := d.readByte()
	return int8(b), err
}

// readInt16 reads a big-endian int16
func (d *Decoder) readInt16() (int16, error) {
	v, err := d.readUint16()
	return int16(v), err
}

// readInt32 reads a big-endian int32
func (d *Decoder) readInt32() (int32, error) {
	v, err := d.readUint32()
	return int32(v), err
}

// readInt64 reads a big-endian int64
func (d *Decoder) readInt64() (int64, error) {
	v, err := d.readUint64()
	return int64(v), err
}

// readFloat32 reads a big-endian float32
func (d *Decoder) readFloat32() (float32, error) {
	v, err := d.readUint32()
	if err != nil {
		return 0, err
	}
	return math.Float32frombits(v), nil
}

// readFloat64 reads a big-endian float64
func (d *Decoder) readFloat64() (float64, error) {
	v, err := d.readUint64()
	if err != nil {
		return 0, err
	}
	return math.Float64frombits(v), nil
}

// enterContainer increments depth and checks MaxDepth
func (d *Decoder) enterContainer() error {
	d.depth++
	if d.depth > d.cfg.MaxDepth {
		return ErrMaxDepthExceeded
	}
	return nil
}

// leaveContainer decrements depth
func (d *Decoder) leaveContainer() {
	d.depth--
}

// validateStringLen checks if length is valid for a string
func (d *Decoder) validateStringLen(length int) error {
	if length > d.cfg.MaxStringLen {
		return ErrStringTooLong
	}
	if !d.hasBytes(length) {
		return ErrUnexpectedEOF
	}
	return nil
}

// validateBinaryLen checks if length is valid for binary data
func (d *Decoder) validateBinaryLen(length int) error {
	if length > d.cfg.MaxBinaryLen {
		return ErrBinaryTooLong
	}
	if !d.hasBytes(length) {
		return ErrUnexpectedEOF
	}
	return nil
}

// claimValues records that a container header declared n more values and
// returns ErrUnexpectedEOF if the input cannot hold them. Every value takes at
// least one byte of its own, so the total declared across a message can never
// exceed its size. Checking the running total, not just each header, keeps
// nested containers from each reserving memory for the same remaining bytes.
func (d *Decoder) claimValues(n int) error {
	if !d.hasBytes(n) || n > len(d.data)-d.claimed {
		return ErrUnexpectedEOF
	}
	d.claimed += n
	return nil
}

// validateArrayLen checks an array header against MaxArrayLen and the input
// size. Call it exactly once per array, before allocating.
func (d *Decoder) validateArrayLen(length int) error {
	if length > d.cfg.MaxArrayLen {
		return ErrArrayTooLong
	}
	return d.claimValues(length)
}

// validateMapLen checks a map header against MaxMapLen and the input size,
// counting a key and a value per entry. Call it exactly once per map, before
// allocating.
func (d *Decoder) validateMapLen(length int) error {
	if length > d.cfg.MaxMapLen {
		return ErrMapTooLong
	}
	return d.claimValues(length * 2)
}

// validateExtLen checks if length is valid for ext data
func (d *Decoder) validateExtLen(length int) error {
	if length > d.cfg.MaxExtLen {
		return ErrExtTooLong
	}
	if !d.hasBytes(length) {
		return ErrUnexpectedEOF
	}
	return nil
}

// readStringBytes reads a string and returns raw bytes (zero-copy).
// Used by struct decoders and typed decode functions.
func (d *Decoder) readStringBytes() ([]byte, error) {
	format, err := d.readByte()
	if err != nil {
		return nil, err
	}

	var length int
	if isFixstr(format) {
		length = fixstrLen(format)
	} else {
		switch format {
		case formatStr8:
			n, err := d.readUint8()
			if err != nil {
				return nil, err
			}
			length = int(n)
		case formatStr16:
			n, err := d.readUint16()
			if err != nil {
				return nil, err
			}
			length = int(n)
		case formatStr32:
			n, err := d.readUint32()
			if err != nil {
				return nil, err
			}
			length = int(n)
		default:
			return nil, ErrTypeMismatch
		}
	}

	if err := d.validateStringLen(length); err != nil {
		return nil, err
	}
	return d.readBytes(length)
}

// DecodeInt64Array decodes an array of int64 values.
// More efficient than decoding elements individually.
func (d *Decoder) DecodeInt64Array() ([]int64, error) {
	format, err := d.readByte()
	if err != nil {
		return nil, err
	}

	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}

	result := make([]int64, arrLen)
	for i := 0; i < arrLen; i++ {
		format, err := d.readByte()
		if err != nil {
			return nil, err
		}
		result[i], err = d.decodeInt(format)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

// DecodeUint64Array decodes an array of uint64 values.
// More efficient than decoding elements individually.
func (d *Decoder) DecodeUint64Array() ([]uint64, error) {
	format, err := d.readByte()
	if err != nil {
		return nil, err
	}

	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}

	result := make([]uint64, arrLen)
	for i := 0; i < arrLen; i++ {
		format, err := d.readByte()
		if err != nil {
			return nil, err
		}
		result[i], err = d.decodeUint(format)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

// DecodeFloat64Array decodes an array of float64 values.
// More efficient than decoding elements individually.
func (d *Decoder) DecodeFloat64Array() ([]float64, error) {
	format, err := d.readByte()
	if err != nil {
		return nil, err
	}

	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}

	result := make([]float64, arrLen)
	for i := 0; i < arrLen; i++ {
		format, err := d.readByte()
		if err != nil {
			return nil, err
		}
		v, err := d.decodeFloat(format)
		if err != nil {
			return nil, err
		}
		result[i] = v
	}
	return result, nil
}

// DecodeStringArray decodes an array of strings (with copy).
// More efficient than decoding elements individually.
func (d *Decoder) DecodeStringArray() ([]string, error) {
	format, err := d.readByte()
	if err != nil {
		return nil, err
	}

	arrLen, err := d.parseArrayLen(format)
	if err != nil {
		return nil, err
	}
	if err := d.validateArrayLen(arrLen); err != nil {
		return nil, err
	}

	result := make([]string, arrLen)
	for i := 0; i < arrLen; i++ {
		bytes, err := d.readStringBytes()
		if err != nil {
			return nil, err
		}
		result[i] = string(bytes)
	}
	return result, nil
}

// decodeInt decodes an integer from the given format byte.
func (d *Decoder) decodeInt(format byte) (int64, error) {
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

// decodeUint decodes an unsigned integer from the given format byte.
func (d *Decoder) decodeUint(format byte) (uint64, error) {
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

// decodeFloat decodes a float from the given format byte.
func (d *Decoder) decodeFloat(format byte) (float64, error) {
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
