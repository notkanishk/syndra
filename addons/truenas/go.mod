module syndra/addons/truenas

go 1.27.5

require (
	github.com/gorilla/websocket v1.5.3
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3
	github.com/truenas/api_client_golang v0.0.0-20260827000124-508624041bb3
	go.etcd.io/bbolt v1.5.0
	syndra/addons/strictjson v0.0.0
)

require (
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace syndra/addons/strictjson => ../strictjson

// A patched copy: the close frame raced a request frame and could panic the
// add-on. See third_party/api_client_golang/CHANGES.md.
replace github.com/truenas/api_client_golang => ./third_party/api_client_golang
