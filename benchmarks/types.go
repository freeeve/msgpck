// Package benchmarks compares msgpck with other Go MessagePack libraries. It is
// a separate module so that msgpck itself has no dependencies.
package benchmarks

//go:generate go run github.com/tinylib/msgp@v1.6.5 -tests=false -file types.go

// Medium is an 8-field struct with one slice and one map.
type Medium struct {
	ID       int64             `msgpack:"id" msg:"id" codec:"id"`
	Name     string            `msgpack:"name" msg:"name" codec:"name"`
	Email    string            `msgpack:"email" msg:"email" codec:"email"`
	Age      int               `msgpack:"age" msg:"age" codec:"age"`
	Active   bool              `msgpack:"active" msg:"active" codec:"active"`
	Score    float64           `msgpack:"score" msg:"score" codec:"score"`
	Tags     []string          `msgpack:"tags" msg:"tags" codec:"tags"`
	Metadata map[string]string `msgpack:"metadata" msg:"metadata" codec:"metadata"`
}

// Large is a 23-field struct with three slices and one map.
type Large struct {
	ID           int64             `msgpack:"id" msg:"id" codec:"id"`
	UUID         string            `msgpack:"uuid" msg:"uuid" codec:"uuid"`
	Name         string            `msgpack:"name" msg:"name" codec:"name"`
	Email        string            `msgpack:"email" msg:"email" codec:"email"`
	Phone        string            `msgpack:"phone" msg:"phone" codec:"phone"`
	Address      string            `msgpack:"address" msg:"address" codec:"address"`
	City         string            `msgpack:"city" msg:"city" codec:"city"`
	Country      string            `msgpack:"country" msg:"country" codec:"country"`
	PostalCode   string            `msgpack:"postal_code" msg:"postal_code" codec:"postal_code"`
	Age          int               `msgpack:"age" msg:"age" codec:"age"`
	Score        float64           `msgpack:"score" msg:"score" codec:"score"`
	Rating       float32           `msgpack:"rating" msg:"rating" codec:"rating"`
	Active       bool              `msgpack:"active" msg:"active" codec:"active"`
	Verified     bool              `msgpack:"verified" msg:"verified" codec:"verified"`
	Premium      bool              `msgpack:"premium" msg:"premium" codec:"premium"`
	CreatedAt    int64             `msgpack:"created_at" msg:"created_at" codec:"created_at"`
	UpdatedAt    int64             `msgpack:"updated_at" msg:"updated_at" codec:"updated_at"`
	LoginCount   uint32            `msgpack:"login_count" msg:"login_count" codec:"login_count"`
	FailedLogins uint16            `msgpack:"failed_logins" msg:"failed_logins" codec:"failed_logins"`
	Tags         []string          `msgpack:"tags" msg:"tags" codec:"tags"`
	Roles        []string          `msgpack:"roles" msg:"roles" codec:"roles"`
	Scores       []int64           `msgpack:"scores" msg:"scores" codec:"scores"`
	Metadata     map[string]string `msgpack:"metadata" msg:"metadata" codec:"metadata"`
}
