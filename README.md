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
| **msgpck** cached codecs | 164 | 325 | 437 | 832 | -- | -- |
| **msgpck** cached, zero-copy | -- | 240 | -- | 617 | -- | -- |
| **msgpck** `Marshal`/`Unmarshal` | 331 | 488 | 841 | 1199 | **221** | 551 |
| tinylib/msgp v1.6.5 (generated code) | **132** | **239** | **263** | **551** | 260 | **516** |
| vmihailenco/msgpack v5.4.1 | 407 | 635 | 1077 | 1789 | 500 | 728 |
| shamaton/msgpack v3.3.0 | 333 | 426 | 775 | 1081 | 1145 | 1181 |
| ugorji/go/codec v1.3.2 | 317 | 466 | 677 | 1175 | 351 | 1205 |
| hashicorp/go-msgpack v2.1.5 | 557 | 767 | 1278 | 2042 | 978 | 1706 |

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
| SmallStruct Encode | 75 ns | 1 |
| MediumStruct Encode | 160 ns | 1 |
| LargeStruct Encode | 435 ns | 2 |
| SmallStruct Decode | 43 ns | 2 |
| SmallStruct Decode (`zeroCopy: true`) | 34 ns | 1 |
| MediumStruct Decode | 316 ns | 13 |
| MediumStruct Decode (`zeroCopy: true`) | 236 ns | 4 |
| LargeStruct Decode | 822 ns | 30 |
| LargeStruct Decode (`zeroCopy: true`) | 601 ns | 6 |

### Generic Slice (1M items - simulates database column storage)
| Operation | msgpck | allocs |
|-----------|--------|--------|
| 1M int64 Encode | 4.6 ms | 16 |
| 1M int64 Decode | 4.2 ms | 2 |
| 1M uint16 Encode | 4.5 ms | 15 |
| 1M uint16 Decode | 3.4 ms | 2 |

### Map Operations
| Operation | msgpck | allocs |
|-----------|--------|--------|
| SmallMap Encode (`Marshal`) | 68 ns | 1 |
| MediumMap Encode (`Marshal`) | 220 ns | 1 |
| SmallMap Decode (`Unmarshal`) | 148 ns | 7 |
| MediumMap Decode (`Unmarshal`) | 533 ns | 33 |
| StringMap Decode (`Unmarshal`) | 206 ns | 11 |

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

When your input buffer outlives the decoded result (common in databases), skip string allocations entirely:

```go
// Get cached zero-copy decoder
dec := msgpck.GetStructDecoder[User](true)

// Strings point directly into 'data' - no copies
dec.Decode(data, &user)
```

**Warning**: Zero-copy strings are only valid while the input buffer exists. Copy strings if you need them to outlive the buffer.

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
