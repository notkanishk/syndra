package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gorilla/websocket"
	truenas "github.com/truenas/api_client_golang/truenas_api"
)

// A NAS that drops the connection mid-request must not crash the add-on.
//
// The client library's reader goroutine answers a read error with Close, and
// Close wrote its close frame with WriteMessage while a Call could still be
// writing its request frame. gorilla allows one writer at a time (only Close
// and WriteControl may run beside it), so that was a data race and, when the
// two met, "concurrent write to websocket connection" — a panic on the
// library's goroutine, which no recover in the add-on can catch. The vendored
// patch (third_party/api_client_golang/CHANGES.md) sends the close frame with
// WriteControl.
//
// The calls are serialised as `NAS.invoke` serialises them, so the only second
// writer left is the library's own Close. Run under -race (CI does): the race
// is reported whether or not the two writes overlap in time, because nothing
// orders the last request's write before Close's.
func TestADroppedConnectionDoesNotRaceTheCloseFrame(t *testing.T) {
	const answered = 3 // requests answered before the drop
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		for i := 0; ; i++ {
			_, msg, err := ws.ReadMessage()
			if err != nil {
				return
			}
			if i == answered {
				// A request is on the wire and its caller is waiting: drop.
				ws.UnderlyingConn().Close()
				return
			}
			var req struct {
				ID int `json:"id"`
			}
			_ = json.Unmarshal(msg, &req)
			_ = ws.WriteJSON(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": true})
		}
	}))
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")

	var clients sync.WaitGroup
	for range 4 {
		clients.Add(1)
		go func() {
			defer clients.Done()
			c, err := truenas.NewClient(url, true)
			if err != nil {
				t.Errorf("dial: %v", err)
				return
			}
			defer c.Close()
			var wire sync.Mutex // as NAS.callMu
			var calls sync.WaitGroup
			for range 4 {
				calls.Add(1)
				go func() {
					defer calls.Done()
					for {
						wire.Lock()
						_, err := c.Call("core.ping", 1, []any{})
						wire.Unlock()
						if err != nil {
							return
						}
					}
				}()
			}
			calls.Wait()
		}()
	}
	clients.Wait()
}

// A client that skips certificate checks must not turn them off for every
// later connection in the process (CHANGES.md, the dialer copy).
func TestSkippingCertificateChecksLeavesTheSharedDialerAlone(t *testing.T) {
	c, err := truenas.NewClient("wss://127.0.0.1:1", false)
	if err == nil {
		c.Close()
	}
	if websocket.DefaultDialer.TLSClientConfig != nil {
		t.Fatal("NewClient changed gorilla's shared DefaultDialer")
	}
}
