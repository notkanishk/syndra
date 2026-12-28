module syndra/addons/truenas

go 1.27.5

require (
	github.com/gorilla/websocket v1.5.3
	github.com/truenas/api_client_golang v0.0.0-20250820184128-fc6edc0b6ebe
	go.etcd.io/bbolt v1.5.0
)

require golang.org/x/sys v0.45.0 // indirect

// A patched copy: the close frame raced a request frame and could panic the
// add-on. See third_party/api_client_golang/CHANGES.md.
replace github.com/truenas/api_client_golang => ./third_party/api_client_golang
