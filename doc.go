// Package msgpck encodes and decodes MessagePack.
//
// # Choosing an API
//
// [Marshal] and [Unmarshal] work like their encoding/json counterparts and
// are the place to start:
//
//	data, err := msgpck.Marshal(user)
//	err = msgpck.Unmarshal(data, &user)
//
// [GetStructEncoder] and [GetStructDecoder] return a codec bound to one struct
// type. They skip the per-call type lookup, and the decoder can optionally
// share memory with the input instead of copying strings. Their output and
// their errors are identical to Marshal's and Unmarshal's, so the two can be
// mixed freely.
//
// [Encoder] and [Decoder] write and read one value at a time, for formats
// that are not a single Go value. [Decoder.Decode] returns a [Value] that
// describes any message without a Go type to decode into.
//
// # Structs
//
// A struct is written as a map. Each exported field is keyed by the name in
// its `msgpack` tag, or by its Go field name:
//
//	type User struct {
//	    Name  string `msgpack:"name"`
//	    Email string `msgpack:"email,omitempty"` // left out when empty
//	    Token string `msgpack:"-"`               // never written or read
//	    Age   int                                // keyed "Age"
//	}
//
// Fields of an embedded struct are written as if they belonged to the outer
// struct, unless the embedded field has a tag that names it. When two fields
// share a name, the less deeply embedded one is used.
//
// When decoding, keys must match field names exactly, including case. Unknown
// keys are skipped, and fields that are missing from the input keep the values
// they had.
//
// # Type mapping
//
// Go values are written as follows, and each form is accepted when decoding
// into the same Go type:
//
//   - bool, strings and floats: the matching MessagePack type
//   - integers: the smallest integer format that holds the value
//   - []byte: binary (strings are also accepted when decoding)
//   - other slices and arrays: arrays
//   - maps and structs: maps
//   - time.Time: the timestamp extension
//   - [Ext]: an extension with the given type
//   - nil pointers, slices, maps and interfaces: nil
//
// Decoding converts between number formats when the value fits: any integer
// format decodes into any integer type that can hold the value, and integers
// decode into floats. A number that does not fit returns [ErrOverflow]. A nil
// in the input sets its target to the zero value.
//
// Decoding into an interface (any) produces nil, bool, int64, float64,
// string, []byte, []any, map[string]any, time.Time for timestamps and [Ext]
// for other extensions. Unsigned values above the int64 range are the one
// exception to int64, and produce uint64.
//
// # Memory sharing
//
// Unmarshal and the default struct decoder return values that own their
// memory. Zero-copy struct decoders, [Decoder.Decode] and [Decoder.DecodeAny]
// return strings and byte slices that point into the input, which must then
// stay unchanged for as long as those values are in use. See
// [GetStructDecoder] for the details.
//
// # Limits
//
// Decoding untrusted input is bounded by a [Config]: maximum string, binary,
// array, map and extension sizes and a maximum nesting depth. [DefaultConfig]
// applies unless a function takes a Config.
//
// # Concurrency
//
// Marshal, Unmarshal and the other package functions may be called from
// multiple goroutines, and so may the methods of a [StructEncoder] or
// [StructDecoder]. An [Encoder] or [Decoder] holds the state of one message
// and must not be used by two goroutines at once.
package msgpck
