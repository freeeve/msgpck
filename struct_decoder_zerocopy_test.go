package msgpck

import "testing"

// TestZeroCopyLeavesReceiverUnchanged checks that asking a cached decoder for
// a zero-copy version does not change it for its other users.
func TestZeroCopyLeavesReceiverUnchanged(t *testing.T) {
	type record struct {
		Name string `msgpack:"name"`
		Data []byte `msgpack:"data"`
	}
	data, err := Marshal(record{Name: "Alice", Data: []byte("bytes")})
	if err != nil {
		t.Fatalf(errMsgMarshalFailed, err)
	}
	safe := GetStructDecoder[record](false)
	zeroCopy := safe.ZeroCopy()

	var copied, shared record
	if err := safe.Decode(data, &copied); err != nil {
		t.Fatalf(errMsgDecodeFailed, err)
	}
	if err := zeroCopy.Decode(data, &shared); err != nil {
		t.Fatalf(errMsgDecodeFailed, err)
	}
	for i := range data {
		data[i] = 'X'
	}
	if copied.Name != "Alice" || string(copied.Data) != "bytes" {
		t.Errorf("safe decoder shared the input: %q %q", copied.Name, copied.Data)
	}
	if shared.Name != "XXXXX" || string(shared.Data) != "XXXXX" {
		t.Errorf("zero-copy decoder copied the input: %q %q", shared.Name, shared.Data)
	}
}
