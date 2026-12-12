package nativepresenter

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#include "api.h"
#include "host.h"
*/
import "C"

import (
	"errors"
	"runtime/cgo"
)

type Mode uint64

const (
	BadUsage Mode = iota
	BadTarget
	PinHerdr
	PinRex
	Inspect
	Focus
	Unpin
)

// Request decodes the native command grammar before any filesystem access.
func Request(argc int, validEntry bool, argv [6]string) Mode {
	var result C.uint64_t
	if !C.vive_sm_presenter_request(C.uint64_t(argc), bit(validEntry), data(argv[0]), size(argv[0]), data(argv[2]), size(argv[2]),
		data(argv[3]), size(argv[3]), data(argv[4]), size(argv[4]), data(argv[5]), size(argv[5]), &result) {
		return BadUsage
	}
	return Mode(result)
}

type Operation uint64

const (
	Refuse Operation = iota
	Remove
	LoadPin
	HashBinding
	CompareBinding
	HerdrCall
	RexCall
	SavePin
	Report
)

type call struct {
	effect func(Operation, uint64) (uint64, error)
	err    error
}

//export sm_presenter_effect
func sm_presenter_effect(handle, operation, argument C.uint64_t, value *C.uint64_t) C.bool {
	c := cgo.Handle(handle).Value().(*call)
	v, err := c.effect(Operation(operation), uint64(argument))
	if err != nil {
		c.err = err
		return false
	}
	*value = C.uint64_t(v)
	return true
}

// Present runs synchronously under the map lock. The checked native call
// unwinds immediately on host failure; a handle never escapes the call.
func Present(mode Mode, kind string, effect func(Operation, uint64) (uint64, error)) error {
	c := &call{effect: effect}
	h := cgo.NewHandle(c)
	defer h.Delete()
	var result C.uint64_t
	if !C.vive_sm_presenter_present(C.uint64_t(h), C.uint64_t(mode), data(kind), size(kind), &result) || result != 1 {
		if c.err != nil {
			return c.err
		}
		return errors.New("native presenter workflow refused")
	}
	return nil
}
