// Package nativeharness admits exact local harness identities and checked bind transactions.
package nativeharness

// #cgo CFLAGS: -I${SRCDIR}/../viveruntime
// #include "api.h"
// #include "host.h"
import "C"

import (
	"errors"
	"github.com/shahzadlone/session-map/internal/nativethread"
	"path/filepath"
	"runtime/cgo"
	"unsafe"
)

func ptr(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }
func word(b bool) C.uint64_t {
	if b {
		return 1
	}
	return 0
}

const (
	Invalid = iota
	Help
	Inspect
	Bind
	Transfer
)
const (
	Pi = 1 + iota
	Codex
	Claude
)

func Kind(s string) int {
	var k C.uint64_t
	if !C.vive_sm_harness_kind(ptr(s), C.size_t(len(s)), &k) {
		return 0
	}
	return int(k)
}
func Request(args []string) int {
	var a [2]string
	copy(a[:], args)
	var r C.uint64_t
	if !C.vive_sm_harness_request(C.uint64_t(len(args)), ptr(a[0]), C.size_t(len(a[0])), ptr(a[1]), C.size_t(len(a[1])), &r) {
		return Invalid
	}
	return int(r)
}
func ValidShape(name, id, journal string, local, omp bool) bool {
	if name == "" && id == "" && journal == "" {
		return true
	}
	var r C.uint64_t
	return bool(C.vive_sm_harness_shape(ptr(name), C.size_t(len(name)), 1, word(local), word(omp), word(nativethread.PackedID(id, id)), word(filepath.IsAbs(journal)), &r)) && r == 1
}

type Effect uint64

const (
	Local Effect = 1 + iota
	InspectSelection
	Construct
	Verify
	Prior
	Save
)

type call struct {
	fn  func(Effect) (uint64, error)
	err error
}

//export sm_harness_effect
func sm_harness_effect(h, op C.uint64_t, fact *C.uint64_t) C.bool {
	c := cgo.Handle(h).Value().(*call)
	v, err := c.fn(Effect(op))
	if err != nil {
		c.err = err
		return false
	}
	*fact = C.uint64_t(v)
	return true
}
func BindSession(fn func(Effect) (uint64, error)) error {
	c := &call{fn: fn}
	h := cgo.NewHandle(c)
	defer h.Delete()
	var r C.uint64_t
	if C.vive_sm_harness_bind(C.uint64_t(h), &r) {
		switch r {
		case 1:
			return nil
		case 2:
			return errors.New("only a local entry may bind a host harness")
		case 3:
			return errors.New("native conversation does not match the selected checkout")
		case 4:
			return errors.New("entry already has an authorization; unbind it before choosing a different session")
		}
	}
	if c.err != nil {
		return c.err
	}
	return errors.New("native harness transaction refused")
}
