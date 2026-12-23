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
| **msgpck** cached codecs | 158 | 304 | 392 | 690 | -- | -- |
| **msgpck** cached, zero-copy | -- | **219** | -- | **476** | -- | -- |
| **msgpck** `Marshal`/`Unmarshal` | 182 | 347 | 422 | 753 | **209** | 555 |
| tinylib/msgp v1.6.5 (generated code) | **136** | 248 | **268** | 564 | 264 | **526** |
| vmihailenco/msgpack v5.4.1 | 410 | 646 | 1085 | 1782 | 498 | 755 |
| shamaton/msgpack v3.3.0 | 348 | 442 | 781 | 1098 | 1215 | 1220 |
| ugorji/go/codec v1.3.2 | 322 | 480 | 649 | 1194 | 359 | 1249 |
| hashicorp/go-msgpack v2.1.5 | 575 | 789 | 1297 | 2086 | 1007 | 1723 |

Medium is an 8-field struct, Large a 23-field struct, and Map an 8-entry
`map[string]any`. Measured in December 2026 on an Apple M3 Max with Go 1.27.5.
Results depend on your data, so measure with your own payloads.

The comparison is a separate module, which keeps msgpck free of dependencies:
```bash
cd benchmarks && go test -bench=. -benchmem
```

### Struct Operations (using cached `GetStructEncoder`/`GetStructDecoder`)
| Operation | msgpck | allocs |
|-----------|--------|--------|
| SmallStruct Encode | 38 ns | 1 |
| MediumStruct Encode | 148 ns | 1 |
| LargeStruct Encode | 366 ns | 1 |
| SmallStruct Decode | 41 ns | 2 |
| SmallStruct Decode (`zeroCopy: true`) | 32 ns | 1 |
| MediumStruct Decode | 290 ns | 13 |
| MediumStruct Decode (`zeroCopy: true`) | 207 ns | 4 |
| LargeStruct Decode | 653 ns | 30 |
| LargeStruct Decode (`zeroCopy: true`) | 445 ns | 6 |

### Generic Slice (1M items - simulates database column storage)
| Operation | msgpck | allocs |
|-----------|--------|--------|
| 1M int64 Encode | 4.8 ms | 3 |
| 1M int64 Decode | 4.1 ms | 3 |
| 1M uint16 Encode | 5.3 ms | 3 |
| 1M uint16 Decode | 3.5 ms | 2 |

### Map Operations
| Operation | msgpck | allocs |
|-----------|--------|--------|
| SmallMap Encode (`Marshal`) | 65 ns | 1 |
| MediumMap Encode (`Marshal`) | 205 ns | 1 |
| SmallMap Decode (`Unmarshal`) | 145 ns | 7 |
| MediumMap Decode (`Unmarshal`) | 534 ns | 33 |
| StringMap Decode (`Unmarshal`) | 209 ns | 11 |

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

### Supported Field Types

The cached struct codecs support:
- **Primitives**: all int/uint sizes (8/16/32/64), float32/64, bool, string
- **Slices**: `[]T` for all primitive types, `[]string`, `[]byte`
- **Maps**: `map[string]string`, `map[string]any`, nested maps
- **Nested structs**: automatically handled
- **Pointers**: pointer fields are supported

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

The API matches `encoding/json`:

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

// Streaming API
enc := msgpck.NewEncoder(nil)
enc.EncodeTimestamp(time.Now())

dec := msgpck.NewDecoder(data)
t, _ := dec.DecodeTimestamp()

// Convert extension values
ext, _ := dec.DecodeExt()
if msgpck.IsTimestamp(ext) {
    t, _ := msgpck.ExtToTimestamp(ext)
}
```

## Concurrency

All public APIs are concurrent-safe:
- `Marshal` and `Unmarshal` functions use internal pools
- `GetStructEncoder[T]()`, `GetStructDecoder[T](zeroCopy)` return cached, thread-safe codecs
- `StructEncoder` and `StructDecoder` instances are safe to use from multiple goroutines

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
