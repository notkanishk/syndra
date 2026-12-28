# Local changes to api_client_golang

A copy of github.com/truenas/api_client_golang at upstream commit
`508624041bb3` (pseudo-version `v0.0.0-20260827000124-508624041bb3`, the
version the add-on pinned, copied 28 Dec 2026; the earlier copy of
`fc6edc0b6ebe` differed from it only in `README.md`), used through a
`replace` in `addons/truenas/go.mod`. Licensed LGPL-3.0 (`LICENSE`,
unchanged). Kept: `truenas_api/`, `go.mod`, `go.sum`, `LICENSE` and
`README.md`. Upstream's `examples/` and its root `truenas_go.go` command are
not built by the add-on and are left out.

Three changes, all in `truenas_api/truenas_api.go`, plus a one-line notice at
its top pointing here; nothing else differs:

1. `Close` sends the close frame with `WriteControl` (one-second deadline)
   instead of `WriteMessage`. `listen` calls `Close` on a read error, on its
   own goroutine, while `Call` may be writing a request without the client's
   lock. gorilla/websocket allows one concurrent writer, except `Close` and
   `WriteControl` (doc.go, "Concurrency"), so the old frame was a data race
   and, when the two overlapped, `panic: concurrent write to websocket
   connection` on the library's goroutine: the add-on exited when TrueNAS
   dropped the connection mid-request.
2. `Close` always closes the socket. It returned early when the close frame
   failed to send, leaking the connection's file descriptor.
3. `NewClientWithCallback` copies `websocket.DefaultDialer` instead of setting
   `TLSClientConfig` on the shared one, which turned TLS verification off for
   every other user of the default dialer in the process.

Tests: `addons/truenas/client_close_race_test.go` (change 1 under `-race`,
and change 3).

Upstream is archived (August 2026) and names github.com/truenas/api-client-go
as its replacement, which already fixes change 1. Drop this copy, and the
`replace`, when the add-on moves to that client. Ticket:
`openspec/changes/addon-platform/tasks.md` 38.1. Until then, a version bump is
a fresh copy with these three changes re-applied.
