package msgpck_test

import (
	"errors"
	"fmt"
	"time"

	"github.com/freeeve/msgpck"
)

type exampleUser struct {
	Name  string   `msgpack:"name"`
	Age   int      `msgpack:"age"`
	Email string   `msgpack:"email,omitempty"`
	Tags  []string `msgpack:"tags"`
}

func Example() {
	data, err := msgpck.Marshal(exampleUser{Name: "Ada", Age: 36, Tags: []string{"admin"}})
	if err != nil {
		panic(err)
	}

	var user exampleUser
	if err := msgpck.Unmarshal(data, &user); err != nil {
		panic(err)
	}
	fmt.Printf("%+v\n", user)
	// Output: {Name:Ada Age:36 Email: Tags:[admin]}
}

// Decoding into a map shows the Go types chosen when the input, not a struct,
// decides them.
func ExampleUnmarshal_map() {
	data, _ := msgpck.Marshal(exampleUser{Name: "Ada", Age: 36})

	var m map[string]any
	if err := msgpck.Unmarshal(data, &m); err != nil {
		panic(err)
	}
	fmt.Printf("%T %T %T\n", m["name"], m["age"], m["tags"])
	// Output: string int64 <nil>
}

// A number that does not fit its target is an error, never a wrapped value.
func ExampleUnmarshal_overflow() {
	data, _ := msgpck.Marshal(300)

	var small uint8
	err := msgpck.Unmarshal(data, &small)
	fmt.Println(errors.Is(err, msgpck.ErrOverflow))
	// Output: true
}

// A cached codec is created once per struct type and can be shared by all
// goroutines.
func ExampleGetStructEncoder() {
	enc := msgpck.GetStructEncoder[exampleUser]()
	dec := msgpck.GetStructDecoder[exampleUser](false)

	data, err := enc.Encode(&exampleUser{Name: "Ada", Age: 36})
	if err != nil {
		panic(err)
	}
	var user exampleUser
	if err := dec.Decode(data, &user); err != nil {
		panic(err)
	}
	fmt.Println(user.Name, user.Age)
	// Output: Ada 36
}

// With zero-copy decoding, strings point into the input. They are valid only
// while the input is unchanged.
func ExampleGetStructDecoder_zeroCopy() {
	data, _ := msgpck.Marshal(exampleUser{Name: "Ada"})

	var user exampleUser
	if err := msgpck.GetStructDecoder[exampleUser](true).Decode(data, &user); err != nil {
		panic(err)
	}
	// user.Name points into data, which must not be modified or reused while
	// user is in use.
	fmt.Println(user.Name)
	// Output: Ada
}

// time.Time fields are written as MessagePack timestamps and read back in UTC.
func ExampleMarshal_time() {
	type event struct {
		At time.Time `msgpack:"at"`
	}
	data, _ := msgpck.Marshal(event{At: time.Date(2024, 5, 1, 12, 0, 0, 0, time.UTC)})

	var got event
	if err := msgpck.Unmarshal(data, &got); err != nil {
		panic(err)
	}
	fmt.Println(got.At)
	// Output: 2024-05-01 12:00:00 +0000 UTC
}

// An Encoder writes values one at a time into a buffer it reuses.
func ExampleEncoder() {
	enc := msgpck.NewEncoder(64)
	enc.EncodeArrayHeader(2)
	enc.EncodeString("temperature")
	enc.EncodeFloat64(21.5)

	dec := msgpck.NewDecoder(enc.Bytes())
	v, err := dec.DecodeAny()
	if err != nil {
		panic(err)
	}
	fmt.Println(v)
	// Output: [temperature 21.5]
}

// Limits protect against hostile input. Limits left at zero keep their
// defaults.
func ExampleUnmarshalWithConfig() {
	data, _ := msgpck.Marshal([]int{1, 2, 3})

	var nums []int
	err := msgpck.UnmarshalWithConfig(data, &nums, msgpck.Config{MaxArrayLen: 2})
	fmt.Println(errors.Is(err, msgpck.ErrArrayTooLong))
	// Output: true
}
