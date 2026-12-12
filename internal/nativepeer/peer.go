// Package nativepeer binds the peer workflows and evidence policy to their OS effects.
package nativepeer

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#include "api.h"
*/
import "C"

import (
	"errors"
	"runtime/cgo"
	"unsafe"
)

func text(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }
func size(s string) C.size_t   { return C.size_t(len(s)) }
func bit(b bool) C.uint64_t {
	if b {
		return 1
	}
	return 0
}

const (
	Bad = iota
	Bind
	Unbind
	Status
	Inspect
	Attach
	Server
)
const (
	Unobserved = iota
	Running
	Stopped
	Blocked
	Unavailable
	Mismatch
)
const (
	Install = iota + 1
	Remove
	Report
	Terminal
	Observe
	Cache
	Connect
	Registration
	Plan
	Fence
	Reply
	Enter
)

func Request(cmd string, n int) int {
	var r C.uint64_t
	if !C.vive_sm_peer_request(text(cmd), size(cmd), C.uint64_t(n), &r) {
		return Bad
	}
	return int(r)
}

const (
	BayRelease = 1
	MSBRelease = 2
)

func Qualified(kind int, sha string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_peer_qualified(C.uint64_t(kind), text(sha), size(sha), &r)) && r == 1
}

func Endpoint(host, user string, port int, ipv6 bool) bool {
	var r C.uint64_t
	return bool(C.vive_sm_peer_endpoint(text(host), size(host), text(user), size(user), C.uint64_t(port), bit(ipv6), &r)) && r == 1
}
func State(version int, exact bool, gen, want uint64, runtime, phase, decision string) int {
	var r C.uint64_t
	if !C.vive_sm_peer_state(C.uint64_t(version), bit(exact), C.uint64_t(gen), C.uint64_t(want), text(runtime), size(runtime), text(phase), size(phase), text(decision), size(decision), &r) {
		return Unavailable
	}
	return int(r)
}

type Effect func(int) (int, error)
type call struct {
	effect Effect
	err    error
}

//export sm_peer_effect
func sm_peer_effect(h, op C.uint64_t) C.uint64_t {
	c := cgo.Handle(h).Value().(*call)
	if c.err != nil {
		return 0
	}
	n, err := c.effect(int(op))
	c.err = err
	if err != nil {
		return 0
	}
	return C.uint64_t(n)
}
func (c *call) result(ok C.bool, r C.uint64_t) error {
	if c.err != nil {
		return c.err
	}
	if ok {
		switch r {
		case 0:
			return nil
		case 1:
			return errors.New("peer requires an existing Bay map entry")
		case 2:
			return errors.New("no approved peer for this exact map entry and Bay ID")
		case 3:
			return errors.New("peer unavailable or identity changed; no attach authorized")
		case 4:
			return errors.New("peer attach refused: exact live target not verified")
		}
	}
	return errors.New("peer workflow refused")
}
func Client(mode int, kind string, matches bool, f Effect) error {
	c := &call{effect: f}
	h := cgo.NewHandle(c)
	defer h.Delete()
	var r C.uint64_t
	ok := C.vive_sm_peer_client(C.uint64_t(h), C.uint64_t(mode), text(kind), size(kind), bit(matches), &r)
	return c.result(ok, r)
}
func Serve(attach bool, f Effect) error {
	c := &call{effect: f}
	h := cgo.NewHandle(c)
	defer h.Delete()
	var r C.uint64_t
	ok := C.vive_sm_peer_serve(C.uint64_t(h), bit(attach), &r)
	return c.result(ok, r)
}
