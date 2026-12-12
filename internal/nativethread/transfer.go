package nativethread

// #include "api.h"
// #include "host.h"
import "C"

import (
	"errors"
	"runtime/cgo"
	"unsafe"
)

type transferCall struct {
	effect func(string, uint64) (uint64, error)
	err    error
}

//export sm_thread_effect
func sm_thread_effect(handle C.uint64_t, name *C.uint8_t, size C.size_t, arg C.uint64_t) C.uint64_t {
	c := cgo.Handle(handle).Value().(*transferCall)
	// Names and refusal diagnostics are static literals in the trusted Vive
	// driver, never bytes supplied by an archive. Nothing borrows a Go pointer.
	op := unsafe.String((*byte)(unsafe.Pointer(name)), int(size))
	if uint64(arg) == ^uint64(0) {
		c.err = errors.New(op)
		return 0
	}
	result, err := c.effect(op, uint64(arg))
	if err != nil {
		c.err = err
		return 0
	}
	return C.uint64_t(result)
}

// Drive gives the selected native workflow synchronous access to one scoped
// resource provider. The caller owns resource lifetime on every return path.
func Drive(verb int, effect func(string, uint64) (uint64, error)) error {
	call := &transferCall{effect: effect}
	h := cgo.NewHandle(call)
	defer h.Delete()
	var result C.uint64_t
	var ok C.bool
	switch verb {
	case Pack, Unpack:
		ok = C.vive_sm_thread_transfer(C.uint64_t(h), flag(verb == Pack), &result)
	default:
		ok = C.vive_sm_thread_selection(C.uint64_t(h), C.uint64_t(verb), &result)
	}
	if call.err != nil {
		return call.err
	}
	if !bool(ok) || result != 1 {
		return errors.New("native thread operation refused")
	}
	return nil
}
