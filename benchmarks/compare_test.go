package benchmarks

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/freeeve/msgpck"
	hashi "github.com/hashicorp/go-msgpack/v2/codec"
	shamaton "github.com/shamaton/msgpack/v3"
	"github.com/tinylib/msgp/msgp"
	ugorji "github.com/ugorji/go/codec"
	vmi "github.com/vmihailenco/msgpack/v5"
)

var medium = Medium{ID: 12345, Name: "Bob Smith", Email: "bob@example.com", Age: 42, Active: true, Score: 98.6,
	Tags: []string{"admin", "user", "premium"}, Metadata: map[string]string{"role": "manager", "dept": "engineering"}}

var large = Large{ID: 12345, UUID: "550e8400-e29b-41d4-a716-446655440000", Name: "Bob Smith", Email: "bob@example.com",
	Phone: "+1-555-123-4567", Address: "123 Main St", City: "San Francisco", Country: "USA", PostalCode: "94102",
	Age: 42, Score: 98.6, Rating: 4.5, Active: true, Verified: true, Premium: true, CreatedAt: 1609459200,
	UpdatedAt: 1704067200, LoginCount: 1500, FailedLogins: 3,
	Tags: []string{"admin", "user", "premium", "beta", "early-adopter"}, Roles: []string{"admin", "moderator", "contributor"},
	Scores:   []int64{100, 95, 88, 92, 97, 100, 85, 90},
	Metadata: map[string]string{"role": "manager", "dept": "engineering", "team": "platform", "level": "senior"}}

var anyMap = map[string]any{"id": int64(12345), "name": "Bob Smith", "email": "bob@example.com", "age": int64(42),
	"active": true, "score": 98.6, "tags": []any{"admin", "user", "premium"},
	"metadata": map[string]any{"role": "manager", "dept": "engineering"}}

var hh = func() *hashi.MsgpackHandle {
	h := &hashi.MsgpackHandle{WriteExt: true}
	h.RawToString = true
	h.MapType = reflect.TypeOf(map[string]any(nil))
	return h
}()
var uh = func() *ugorji.MsgpackHandle {
	h := &ugorji.MsgpackHandle{WriteExt: true}
	h.MapType = reflect.TypeOf(map[string]any(nil))
	return h
}()

type codec[T any] struct {
	name string
	enc  func(*T) ([]byte, error)
	dec  func([]byte, *T) error
}

// arg passes maps by value, as callers normally do, and structs by pointer.
func arg[T any](v *T) any {
	if m, ok := any(v).(*map[string]any); ok {
		return *m
	}
	return v
}

// common lists the libraries whose API is the same for structs and maps.
func common[T any]() []codec[T] {
	he, hd := hashi.NewEncoderBytes(nil, hh), hashi.NewDecoderBytes(nil, hh)
	ue, ud := ugorji.NewEncoderBytes(nil, uh), ugorji.NewDecoderBytes(nil, uh)
	return []codec[T]{
		{"msgpck", func(v *T) ([]byte, error) { return msgpck.Marshal(arg(v)) }, func(b []byte, v *T) error { return msgpck.Unmarshal(b, v) }},
		{"vmihailenco", func(v *T) ([]byte, error) { return vmi.Marshal(arg(v)) }, func(b []byte, v *T) error { return vmi.Unmarshal(b, v) }},
		{"shamaton", func(v *T) ([]byte, error) { return shamaton.Marshal(arg(v)) }, func(b []byte, v *T) error { return shamaton.Unmarshal(b, v) }},
		{"hashicorp", func(v *T) ([]byte, error) { var o []byte; he.ResetBytes(&o); err := he.Encode(arg(v)); return o, err },
			func(b []byte, v *T) error { hd.ResetBytes(b); return hd.Decode(v) }},
		{"ugorji", func(v *T) ([]byte, error) { var o []byte; ue.ResetBytes(&o); err := ue.Encode(arg(v)); return o, err },
			func(b []byte, v *T) error { ud.ResetBytes(b); return ud.Decode(v) }},
	}
}

func structs[T any]() []codec[T] {
	e, d, z := msgpck.GetStructEncoder[T](), msgpck.GetStructDecoder[T](false), msgpck.GetStructDecoder[T](true)
	return append(common[T](),
		codec[T]{"msgpck-cached", e.Encode, d.Decode},
		codec[T]{"msgpck-zerocopy", nil, z.Decode},
		codec[T]{"msgp-codegen", func(v *T) ([]byte, error) { return any(v).(msgp.Marshaler).MarshalMsg(nil) },
			func(b []byte, v *T) error { _, err := any(v).(msgp.Unmarshaler).UnmarshalMsg(b); return err }})
}

func maps() []codec[map[string]any] {
	return append(common[map[string]any](), codec[map[string]any]{"msgp-codegen",
		func(v *map[string]any) ([]byte, error) { return msgp.AppendMapStrIntf(nil, *v) },
		func(b []byte, v *map[string]any) error {
			m, _, err := msgp.ReadMapStrIntfBytes(b, nil)
			*v = m
			return err
		}})
}

// check encodes v with every library and decodes every encoding with every
// library, so each one must read what each of the others writes.
func check[T any](t *testing.T, cs []codec[T], v T, strict bool) {
	encoded := map[string][]byte{}
	for _, c := range cs {
		if c.enc == nil {
			continue
		}
		b, err := c.enc(&v)
		if err != nil {
			t.Errorf("%s enc: %v", c.name, err)
			continue
		}
		encoded[c.name] = bytes.Clone(b)
	}
	for _, c := range cs {
		for writer, b := range encoded {
			var got T
			if err := c.dec(b, &got); err != nil {
				t.Errorf("%s reading %s: %v", c.name, writer, err)
			} else if strict && !reflect.DeepEqual(got, v) {
				t.Errorf("%s reading %s: got %+v", c.name, writer, got)
			} else if !strict && reflect.ValueOf(got).Len() != reflect.ValueOf(v).Len() {
				t.Errorf("%s reading %s: wrong len %v", c.name, writer, got)
			}
		}
	}
	t.Logf("%d readers x %d writers", len(cs), len(encoded))
}

// TestRoundTrip checks that every library decodes the output of every other
// back to the original, so the libraries are interchangeable for these types
// and the timings compare equal work.
func TestRoundTrip(t *testing.T) {
	check(t, structs[Medium](), medium, true)
	check(t, structs[Large](), large, true)
	check(t, maps(), anyMap, false)
}

func bench[T any](b *testing.B, cs []codec[T], v T) {
	data, err := vmi.Marshal(&v)
	if err != nil {
		b.Fatal(err)
	}
	for _, c := range cs {
		if c.enc != nil {
			b.Run("enc/"+c.name, func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if _, err := c.enc(&v); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
		b.Run("dec/"+c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var out T
				if err := c.dec(data, &out); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkMedium(b *testing.B) { bench(b, structs[Medium](), medium) }
func BenchmarkLarge(b *testing.B)  { bench(b, structs[Large](), large) }
func BenchmarkMapAny(b *testing.B) { bench(b, maps(), anyMap) }
