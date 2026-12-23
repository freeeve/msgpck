package benchmarks

import (
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/freeeve/msgpck"
	"github.com/tinylib/msgp/msgp"
)

// stamped has a time.Time field, the one common type that MessagePack
// libraries do not all write the same way by default.
type stamped struct {
	ID int64     `msgpack:"id" codec:"id"`
	At time.Time `msgpack:"at" codec:"at"`
}

// msgpStamped encodes a stamped the way msgp's generated code does, with
// appendTime writing the time field.
func msgpStamped(appendTime func([]byte, time.Time) []byte) func(*stamped) ([]byte, error) {
	return func(v *stamped) ([]byte, error) {
		b := msgp.AppendMapHeader(nil, 2)
		b = msgp.AppendInt64(msgp.AppendString(b, "id"), v.ID)
		return appendTime(msgp.AppendString(b, "at"), v.At), nil
	}
}

// msgpReadStamped decodes a stamped the way msgp's generated code does.
func msgpReadStamped(b []byte, v *stamped) error {
	n, b, err := msgp.ReadMapHeaderBytes(b)
	for ; err == nil && n > 0; n-- {
		var key []byte
		if key, b, err = msgp.ReadMapKeyZC(b); err != nil {
			break
		}
		switch string(key) {
		case "id":
			v.ID, b, err = msgp.ReadInt64Bytes(b)
		case "at":
			v.At, b, err = msgp.ReadTimeBytes(b)
		default:
			b, err = msgp.Skip(b)
		}
	}
	return err
}

// timeCodecs lists every library with its default handling of time.Time, plus
// msgp writing the standard timestamp extension, which it does on request.
func timeCodecs() []codec[stamped] {
	e, d := msgpck.GetStructEncoder[stamped](), msgpck.GetStructDecoder[stamped](false)
	return append(common[stamped](),
		codec[stamped]{"msgpck-cached", e.Encode, d.Decode},
		codec[stamped]{"msgp", msgpStamped(msgp.AppendTime), msgpReadStamped},
		codec[stamped]{"msgp-timeext", msgpStamped(msgp.AppendTimeExt), nil})
}

// timeInterop returns, for each writer, the readers that fail to recover the
// value it wrote.
func timeInterop(at time.Time) map[string][]string {
	want := stamped{ID: 7, At: at}
	failures := map[string][]string{}
	for _, w := range timeCodecs() {
		data, err := w.enc(&want)
		failures[w.name] = nil
		if err != nil {
			failures[w.name] = []string{"encode failed: " + err.Error()}
			continue
		}
		for _, r := range timeCodecs() {
			if r.dec == nil {
				continue
			}
			var got stamped
			if err := r.dec(data, &got); err != nil || got.ID != want.ID || !got.At.Equal(want.At) {
				failures[w.name] = append(failures[w.name], r.name)
			}
		}
	}
	return failures
}

// TestTimeInterop pins which libraries read each other's time.Time values,
// for a whole-second time and for one with nanoseconds. Every library writes
// the standard timestamp extension (type -1) and reads it from the others,
// with one exception: msgp writes its own extension (type 5) unless asked for
// the standard one, and only msgp reads that.
func TestTimeInterop(t *testing.T) {
	onlyMsgpReads := []string{"hashicorp", "msgpck", "msgpck-cached", "shamaton", "ugorji", "vmihailenco"}
	for name, at := range map[string]time.Time{
		"seconds":     time.Date(2024, 5, 1, 12, 30, 45, 0, time.UTC),
		"nanoseconds": time.Date(2024, 5, 1, 12, 30, 45, 123456789, time.UTC),
	} {
		t.Run(name, func(t *testing.T) {
			for writer, unreadableBy := range timeInterop(at) {
				var want []string
				if writer == "msgp" {
					want = onlyMsgpReads
				}
				sort.Strings(unreadableBy)
				if !slices.Equal(unreadableBy, want) {
					t.Errorf("%s output unreadable by %v, want %v", writer, unreadableBy, want)
				}
			}
		})
	}
}
