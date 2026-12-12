// Package nativebay links the checked route workflow and the canonical planner.
package nativebay

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#cgo noescape vive_sm_bay_phase_row
#cgo nocallback vive_sm_bay_phase_row
#cgo noescape vive_sm_bay_project
#cgo nocallback vive_sm_bay_project
#cgo noescape vive_sm_bay_request
#cgo nocallback vive_sm_bay_request
#include "api.h"
*/
import "C"

import (
	"errors"
	"runtime/cgo"
	"unsafe"

	// host.h calls the linked checked exports for routing and Bay ID syntax.
	_ "github.com/shahzadlone/session-map/internal/nativeplan"
	_ "github.com/shahzadlone/session-map/internal/nativetree"
)

type Operation uint64

const (
	Registry Operation = iota
	ProbeProject
	RecipeMatches
	CheckThread
	LeaseThread
	EnterDirectory
	ExecLocal
	ExecBay
	Deny
	_
	NextBay
	ListRegistry
	Registered
	Doctor
	ApplyMissing
	PriorState
	RecoveryCompatible
)

const InvalidProject = 7

// The service reports raw effects. A failed exact-thread check is an
// observation on preview, an error on open; the workflow decides which.
type Service func(Operation, uint64) (uint64, error)

type Description struct{ Boundary, Source, Reason, Action string }

type call struct {
	service Service
	plan    Description
	err     error
}

func ptr(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }
func word(b bool) C.uint64_t {
	if b {
		return 1
	}
	return 0
}

//export sm_bay_effect
func sm_bay_effect(handle, op, arg C.uint64_t) C.uint64_t {
	c := cgo.Handle(handle).Value().(*call)
	v, err := c.service(Operation(op), uint64(arg))
	if err != nil {
		c.err = err
		return 0
	}
	return C.uint64_t(v)
}

func text(p *C.uint8_t, n C.size_t) string {
	return C.GoStringN((*C.char)(unsafe.Pointer(p)), C.int(n))
}

//export sm_bay_text
func sm_bay_text(handle C.uint64_t, b *C.uint8_t, bl C.size_t, s *C.uint8_t, sl C.size_t, r *C.uint8_t, rl C.size_t, a *C.uint8_t, al C.size_t) C.uint64_t {
	c := cgo.Handle(handle).Value().(*call)
	c.plan = Description{text(b, bl), text(s, sl), text(r, rl), text(a, al)}
	return 1
}

func Route(opening bool, kind string, local, container, thread, pinned bool, service Service) (Description, error) {
	c := &call{service: service}
	h := cgo.NewHandle(c)
	defer h.Delete()
	var done C.uint64_t
	if C.vive_sm_bay_route(C.uint64_t(h), word(opening), ptr(kind), C.size_t(len(kind)), word(local), word(container), word(thread), word(pinned), &done) {
		switch done {
		case 1:
			return c.plan, nil
		case 2:
			return Description{}, errors.New(c.plan.Action + ": " + c.plan.Reason)
		}
	}
	if c.err != nil {
		return Description{}, c.err
	}
	return Description{}, errors.New("native route refused")
}

func Inventory(service Service) bool {
	h := cgo.NewHandle(&call{service: service})
	defer h.Delete()
	var done C.uint64_t
	return bool(C.vive_sm_bay_inventory(C.uint64_t(h), &done)) && done == 1
}

func Project(version int, expected, id, runtime, decision, reason string) uint64 {
	var state C.uint64_t
	if !C.vive_sm_bay_project(C.uint64_t(version), ptr(expected), C.size_t(len(expected)), ptr(id), C.size_t(len(id)), ptr(runtime), C.size_t(len(runtime)), ptr(decision), C.size_t(len(decision)), ptr(reason), C.size_t(len(reason)), &state) {
		return InvalidProject
	}
	return uint64(state)
}

func PhaseRow(id string, length int, cleanPhase, duplicate bool) error {
	var result C.uint64_t
	if !C.vive_sm_bay_phase_row(ptr(id), C.size_t(len(id)), C.uint64_t(length), word(cleanPhase), word(duplicate), &result) || result == 1 {
		return errors.New("invalid Bay status fields")
	}
	if result == 2 {
		return errors.New("duplicate Bay ID in status response")
	}
	return nil
}

func Request(args []string) (id string, json bool, err error) {
	var first, second string
	if len(args) > 0 {
		first = args[0]
	}
	if len(args) > 1 {
		second = args[1]
	}
	var form C.uint64_t
	if C.vive_sm_bay_request(C.uint64_t(len(args)), ptr(first), C.size_t(len(first)), ptr(second), C.size_t(len(second)), &form) {
		switch form {
		case 1:
			return first, false, nil
		case 2:
			return first, true, nil
		case 3:
			return second, true, nil
		}
	}
	return "", false, errors.New("usage: plan ENTRY [--json]")
}
