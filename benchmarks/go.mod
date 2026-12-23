module github.com/freeeve/msgpck/benchmarks

go 1.25

replace github.com/freeeve/msgpck => ../

require (
	github.com/freeeve/msgpck v0.0.0-00010101000000-000000000000
	github.com/hashicorp/go-msgpack/v2 v2.1.5
	github.com/shamaton/msgpack/v3 v3.3.0
	github.com/tinylib/msgp v1.6.5
	github.com/ugorji/go/codec v1.3.2
	github.com/vmihailenco/msgpack/v5 v5.4.1
)

require (
	github.com/philhofer/fwd v1.2.0 // indirect
	github.com/vmihailenco/tagparser/v2 v2.0.0 // indirect
)
