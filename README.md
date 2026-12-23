# msgpck

[![CI](https://github.com/freeeve/msgpck/actions/workflows/ci.yml/badge.svg)](https://github.com/freeeve/msgpck/actions/workflows/ci.yml)
[![Coverage Status](https://coveralls.io/repos/github/freeeve/msgpck/badge.svg?branch=main)](https://coveralls.io/github/freeeve/msgpck?branch=main)
[![Go Report Card](https://goreportcard.com/badge/github.com/freeeve/msgpck)](https://goreportcard.com/report/github.com/freeeve/msgpck)
[![Go Reference](https://pkg.go.dev/badge/github.com/freeeve/msgpck.svg)](https://pkg.go.dev/github.com/freeeve/msgpck)
[![Quality Gate Status](https://sonarcloud.io/api/project_badges/measure?project=freeeve_msgpck&metric=alert_status)](https://sonarcloud.io/summary/new_code?id=freeeve_msgpck)
[![Vulnerabilities](https://sonarcloud.io/api/project_badges/measure?project=freeeve_msgpck&metric=vulnerabilities)](https://sonarcloud.io/summary/new_code?id=freeeve_msgpck)

A high-performance msgpack library for Go, optimized for database and serialization-heavy workloads. Zero external dependencies.

## Why Another Msgpack Library?

Gives how standards proliferate vibes. `s/standards/msgpack libraries/g`

![xkcd: Standards](https://imgs.xkcd.com/comics/standards.png)

I built msgpck for [tinykvs](https://github.com/freeeve/tinykvs), a key-value store where msgpack encoding/decoding is on the hot path. 
I found issues with fuzz testing where vmihailenco would allocate excessively on big maps/arrays, and decided to check out the 
alternatives: shamaton/msgpack, hashicorp/go-msgpack, and tinylib/msgp. I didn't want code generation so tinylib/msgp was out. 
hashicorp/go-msgpack was slow. shamaton/msgpack was better but didn't compete with vmihailenco/msgpack on map[string]any performance. 
So I built msgpck focused on the common case: decoding known struct types and map[string]any with minimal allocations.

## Performance

Compared with other Go MessagePack libraries (median ns/op, lower is better):

| Library | Medium encode | Medium decode | Large encode | Large decode | Map encode | Map decode |
|---|---|---|---|---|---|---|
| **msgpck** cached codecs | 154 | 286 | 378 | 664 | -- | -- |
| **msgpck** cached, zero-copy | -- | **206** | -- | **450** | -- | -- |
| **msgpck** `Marshal`/`Unmarshal` | 174 | 298 | 405 | 675 | **207** | 534 |
| tinylib/msgp v1.6.5 (generated code) | **134** | 242 | **261** | 552 | 260 | **520** |
| vmihailenco/msgpack v5.4.1 | 407 | 639 | 1095 | 1809 | 498 | 743 |
| shamaton/msgpack v3.3.0 | 338 | 426 | 796 | 1087 | 1162 | 1195 |
| ugorji/go/codec v1.3.2 | 317 | 477 | 639 | 1194 | 351 | 1224 |
| hashicorp/go-msgpack v2.1.5 | 580 | 772 | 1321 | 2087 | 977 | 1713 |

Medium is an 8-field struct, Large a 23-field struct, and Map an 8-entry
`map[string]any`. Measured in December 2026 on an Apple M3 Max with Go 1.27.5.
Results depend on your data, so measure with your own payloads.

All six libraries read each other's output for these payloads; the comparison's
tests check every writer against every reader. That includes `time.Time`, with
one exception: tinylib/msgp writes its own time extension (type 5) by default,
which the other libraries, msgpck included, cannot read. Its `AppendTimeExt` and
`WriteTimeExt` write the standard timestamp, which all of them read.

The comparison is a separate module, which keeps msgpck free of dependencies:
```bash
cd benchmarks && go test -bench=. -benchmem
```

### Struct Operations (using cached `GetStructEncoder`/`GetStructDecoder`)
| Operation | msgpck | allocs |
|-----------|--------|--------|
| SmallStruct Encode | 36 ns | 1 |
| MediumStruct Encode | 150 ns | 1 |
| LargeStruct Encode | 378 ns | 1 |
| SmallStruct Decode | 41 ns | 2 |
| SmallStruct Decode (`zeroCopy: true`) | 31 ns | 1 |
| MediumStruct Decode | 283 ns | 13 |
| MediumStruct Decode (`zeroCopy: true`) | 202 ns | 4 |
| LargeStruct Decode | 656 ns | 30 |
| LargeStruct Decode (`zeroCopy: true`) | 424 ns | 6 |

### Generic Slice (1M items - simulates database column storage)
| Operation | msgpck | allocs |
|-----------|--------|--------|
| 1M int64 Encode | 4.9 ms | 3 |
| 1M int64 Decode | 4.2 ms | 3 |
| 1M uint16 Encode | 5.1 ms | 3 |
| 1M uint16 Decode | 2.1 ms | 2 |

### Map Operations
| Operation | msgpck | allocs |
|-----------|--------|--------|
| SmallMap Encode (`Marshal`) | 64 ns | 1 |
| MediumMap Encode (`Marshal`) | 202 ns | 1 |
| SmallMap Decode (`Unmarshal`) | 134 ns | 7 |
| MediumMap Decode (`Unmarshal`) | 510 ns | 33 |
| StringMap Decode (`Unmarshal`) | 200 ns | 11 |

Run msgpck's own benchmarks:
```bash
go test -bench=. -benchmem
```

## Quick Start

```go
import "github.com/freeeve/msgpck"

// Encode any value
data, _ := msgpck.Marshal(map[string]any{"name": "Alice", "age": 30})

// Decode to map
var m map[string]any
msgpck.Unmarshal(data, &m)

// Decode to struct
var user User
msgpck.Unmarshal(data, &user)
```

## Key Features

### Cached Struct Codecs

For hot paths, use cached codecs that avoid reflection on every call:

```go
// Get cached encoder/decoder (created on first use, reused forever)
enc := msgpck.GetStructEncoder[User]()
dec := msgpck.GetStructDecoder[User](false)

// Encode - 0 allocations with pooled buffer
data, _ := enc.Encode(&user)

// Decode - minimal allocations
var user User
dec.Decode(data, &user)
```

Cached codecs and `Marshal`/`Unmarshal` are interchangeable: they write the same bytes and accept the same input. `GetStructEncoder` and `GetStructDecoder` require a struct type and panic for anything else.

### Zero-Copy Mode

By default, decoded values own their memory. When your input buffer stays unchanged for as long as you use the result (common in databases), you can opt in to skipping string and `[]byte` copies:

```go
// Get cached zero-copy decoder
dec := msgpck.GetStructDecoder[User](true)

// Strings and []byte values share memory with 'data' - no copies
dec.Decode(data, &user)
```

**Warning**: zero-copy results share memory with the input. While you use them:
- **Don't modify or reuse the input buffer.** Decoded strings would silently change. Watch out for pooled buffers and buffers you pass to `Read`.
- **Don't write or append to decoded `[]byte` values.** That can overwrite the input.
- **Don't unmap a memory-mapped input.** Reading a string afterward can crash the program.

One retained string also keeps the whole input in memory. Use `strings.Clone` or `bytes.Clone` for values that must outlive the buffer.

`Decoder.Decode` and `Decoder.DecodeAny` share memory with the input in the same way. `Unmarshal` never does.

### Generic Type Support

The struct encoder/decoder fully supports Go generics:

```go
type SortColumn[T cmp.Ordered] struct {
    Values   []T    `msgpack:"values"`
    MaxDocID uint32 `msgpack:"max_doc_id"`
}

// Works with any concrete type
enc := msgpck.GetStructEncoder[SortColumn[int64]]()
dec := msgpck.GetStructDecoder[SortColumn[int64]](false)
```

### Supported Types

`Marshal`, `Unmarshal` and the cached struct codecs share one engine, so they support the same types, produce the same bytes and return the same errors:
- **Primitives**: all int/uint sizes, float32/64, bool, string, and named types based on them
- **Slices and arrays**: of any supported type; `[]byte` is written as binary
- **Maps**: any supported key and value type, including `map[string]any`
- **Structs**: nested, embedded (flattened, as in `encoding/json`) and pointers to them
- **`time.Time`**: the msgpack timestamp extension
- **`msgpck.Ext`**: any other extension type
- **`any`**: decodes to `nil`, `bool`, `int64`, `float64`, `string`, `[]byte`, `[]any`, `map[string]any`, `time.Time` or `Ext`

### Decoding Rules

- Keys match field names exactly (case-sensitive). Unknown keys are skipped; missing fields keep their values.
- Numbers convert when the value fits: any integer format decodes into any integer type that can hold it, and integers decode into floats. A value that doesn't fit returns `ErrOverflow` instead of wrapping.
- `nil` in the input sets its target to the zero value.
- Bytes after the first value are ignored.

## API Reference

### Encoding

```go
// Encode any Go value to msgpack (safe to retain, concurrent-safe)
msgpck.Marshal(v any) ([]byte, error)

// For hot paths: cached struct encoder
enc := msgpck.GetStructEncoder[MyStruct]()
enc.Encode(&src)         // safe to retain (1 alloc)
enc.EncodeWith(e, &src)  // zero-alloc with your own Encoder
```

### Decoding

`Marshal` and `Unmarshal` take the same arguments as their `encoding/json` counterparts:

```go
// Decode to any type - structs, maps, slices, primitives
var user User
msgpck.Unmarshal(data, &user)

var m map[string]any
msgpck.Unmarshal(data, &m)

var s map[string]string
msgpck.Unmarshal(data, &s)

// For hot paths: cached struct decoder
dec := msgpck.GetStructDecoder[MyStruct](false)
dec.Decode(data, &dst)

// Zero-copy cached decoder (strings point into input buffer)
dec := msgpck.GetStructDecoder[MyStruct](true)
dec.Decode(data, &dst)
```

### Timestamps

msgpck supports the msgpack timestamp extension type (-1). Times are encoded using the most compact format and decoded to UTC:

```go
// Encode a time.Time
data := msgpck.MarshalTimestamp(time.Now())

// Decode back to time.Time (UTC)
t, _ := msgpck.UnmarshalTimestamp(data)

// time.Time fields and values work everywhere
data, _ = msgpck.Marshal(struct {
    At time.Time `msgpack:"at"`
}{time.Now()})

// Streaming API
enc := msgpck.NewEncoder(64)
enc.EncodeTimestamp(time.Now())

dec := msgpck.NewDecoder(enc.Bytes())
t, _ = dec.DecodeTimestamp()

// Convert extension values found while inspecting a message
v, _ := msgpck.NewDecoder(data).Decode()
if v.Type == msgpck.TypeExt && msgpck.IsTimestamp(v.Ext) {
    t, _ = msgpck.ExtToTimestamp(v.Ext)
}
```

## Concurrency

- `Marshal`, `Unmarshal` and the other package-level functions are safe to call from multiple goroutines.
- `GetStructEncoder[T]()` and `GetStructDecoder[T](zeroCopy)` return cached codecs that are safe to share between goroutines.
- An `Encoder` or `Decoder` holds the state of one message. Don't use one from two goroutines at once; give each goroutine its own.

## When to Use msgpck vs vmihailenco/msgpack

**Use msgpck when:**
- Encoding/decoding is on your hot path
- You decode the same struct types repeatedly
- You can benefit from zero-copy (database, network buffers)
- You need minimal allocations

**Use vmihailenco/msgpack when:**
- You need custom encoders/decoders for complex types
- You're decoding unknown/dynamic schemas
- Convenience matters more than raw speed

## Compatibility

msgpck produces standard msgpack bytes. Data encoded with vmihailenco/msgpack decodes correctly with msgpck and vice versa.

## License

MIT
