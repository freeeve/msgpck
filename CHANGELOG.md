# Changelog

## v0.4.0

`Marshal`, `Unmarshal`, `Encoder.Encode`, `Decoder.DecodeStruct` and the cached
struct codecs now run on one engine. Before this release they were separate
implementations that disagreed on wire format, accepted input and errors. They
now write the same bytes, accept the same input and return the same errors.

No function was removed or renamed. Some behavior changed, and the section
below lists every change that can affect existing data or code.

### What changes for your data

**Bytes written by `GetStructEncoder` change in four cases.** The cached
encoder now writes what `Marshal` always wrote:

| Field | Before | Now |
| --- | --- | --- |
| Embedded struct | nested map under the type name | fields written into the outer map |
| Nil slice | empty array | nil |
| Empty map or nil pointer with `omitempty` | written | omitted |
| Array (`[N]T`) or `any` field | nil (value lost) | the value |

Data written by earlier versions still decodes: every decoder accepts both the
nested and the flattened form of an embedded struct. Other readers of your data
see the new form once you re-encode. `Marshal` output is unchanged except where
noted under duplicate names below.

**Numbers that do not fit now return `ErrOverflow`.** Before, they wrapped or
were reinterpreted without an error: 300 decoded into a `uint8` as 44, a
negative number into a `uint64` as a huge positive one, and a `uint64` above
the `int64` range into an `int64` as a negative one. Decoding such data now
fails. This is the change most likely to surface in existing data; an
`ErrOverflow` means the value was being corrupted before.

**`any` values decode to consistent types.** Integers decode to `int64`
everywhere, and to `uint64` only when the value is above the `int64` range.
Before, a positive integer in an `any` struct field decoded to `uint64` through
`Unmarshal` but `int64` elsewhere. Timestamps decode to `time.Time` and other
extensions to `Ext`; before, extensions inside `any` values failed to decode in
most paths.

**`nil` resets its target.** A nil in the input sets the field or value to its
zero value everywhere. Before, the cached decoder left the field unchanged,
`Unmarshal` of a top-level nil left the target unchanged, and a nil value in a
`map[string]string` was a type mismatch.

**Duplicate field names resolve to one field.** When two fields have the same
name, the less deeply embedded one is used, then the first declared. Before,
`Marshal` wrote both under the same key.

**Zero `Config` limits mean the default.** `Config{MaxDepth: 32}` now changes
only the depth limit. Before, the limits left at zero rejected all input. A
limit of zero can no longer be used to reject everything.

**Non-string keys in a struct's map are skipped with their value.** Before,
the cached decoder returned a type mismatch and `Unmarshal` could misread the
rest of the message.

**Arrays shorter than the target zero the rest.** Decoding a 1-element array
into a `[3]int` sets the remaining elements to zero, as `encoding/json` does.

**`DecodeAny` shares binary data with the input.** It already shared strings;
`[]byte` values and extension data now follow the same rule. `Unmarshal` still
never shares memory.

### Added

- `time.Time` is supported as a value and as a struct field in every API,
  written as the timestamp extension. Before, it was written as an empty map.
- `Ext` values and fields encode and decode as extension data.
- Integers decode into floats everywhere, not only into struct fields.
- Cached codecs support every type `Marshal` supports, including maps with
  non-string keys (which crashed before), arrays and `any` fields.
- `Unmarshal` into fixed-size arrays.
- `ErrOverflow` and `ErrNilPointer`.
- Package overview and runnable examples in the Go documentation.

### Fixed

- `GetStructDecoder[*T]` wrote the struct over the pointer and adjacent
  memory. `GetStructEncoder` and `GetStructDecoder` now panic with a clear
  message when the type parameter is not a struct type.
- `StructEncoder.Encode(nil)`, `EncodeWith(e, nil)` and
  `StructDecoder.Decode(data, nil)` return `ErrNilPointer` instead of crashing.
- Fields of embedded structs were lost when data written by `Marshal` was read
  by a cached decoder, or the reverse.
- README examples that did not compile, and its claim that `Encoder` and
  `Decoder` are safe for concurrent use. They are not; the package functions
  and the cached codecs are.
