// Package nativeapp runs the checked command workflow. The host owns file
// descriptors and diagnostics; native code receives only a synchronous handle.
package nativeapp

// #cgo CFLAGS: -I${SRCDIR}/../viveruntime
// #include "api.h"
// #include "host.h"
import "C"

import (
	"errors"
	"runtime/cgo"
	"unsafe"
)

type Operation uint64
type Verb uint64

const (
	Bad Operation = iota
	Initialize
	Adapter
	Lock
	Load
	Welcome
	Bindings
	Read
	Edit
	Validate
	Revoke
	Publish
	Report
)
const (
	Init Verb = 1 + iota
	TUI
	List
	ListBindings
	Open
	Enroll
	Plan
	ForkMap
	Thread
	Presenter
	Container
	Recipe
	BindRecipe
	Bind
	Unbind
	Add
	ImportFolders
	Rename
	Reparent
	Retarget
	Remove
	ImportMap
	Recovery
	Checkpoint
	Peer
	Transfer
	Harness
	Order
	Profile
)

type Service func(Operation, Verb) (uint64, error)
type call struct {
	serve Service
	err   error
}

func ptr(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }

//export sm_app_service
func sm_app_service(handle, op, verb C.uint64_t) C.uint64_t {
	c := cgo.Handle(handle).Value().(*call)
	v, err := c.serve(Operation(op), Verb(verb))
	if err != nil {
		c.err = err
		return 0
	}
	return C.uint64_t(v)
}

// OpenService lends one invocation to synchronous Vive code. The returned
// function releases the handle and returns the original host diagnostic.
func OpenService(serve Service) (uint64, func() error) {
	c := &call{serve: serve}
	h := cgo.NewHandle(c)
	return uint64(h), func() error { h.Delete(); return c.err }
}
func Dispatch(cmd string, args []string, serve Service) error {
	h, closeService := OpenService(serve)
	first := ""
	if len(args) > 0 {
		first = args[0]
	}
	var result C.uint64_t
	ok := C.vive_sm_dispatch(C.uint64_t(h), ptr(cmd), C.size_t(len(cmd)), ptr(first), C.size_t(len(first)), C.uint64_t(len(args)), &result)
	if err := closeService(); err != nil {
		return err
	}
	if !ok || result != 1 {
		return errors.New("native command refused")
	}
	return nil
}

type Selection uint64

const (
	StaleTarget Selection = iota
	LoadApproval
	StaleLocal
	StaleContainer
	OpenContainer
	OpenRoute
)

func SelectionAction(prior, current, oldBay, bay string, reloaded, exists, container, thread, dir, argv bool) Selection {
	word := func(b bool) C.uint64_t {
		if b {
			return 1
		}
		return 0
	}
	var result C.uint64_t
	if !C.vive_sm_selection(ptr(prior), C.size_t(len(prior)), ptr(current), C.size_t(len(current)), ptr(oldBay), C.size_t(len(oldBay)), ptr(bay), C.size_t(len(bay)), word(reloaded), word(exists), word(container), word(thread), word(dir), word(argv), &result) {
		return StaleTarget
	}
	return Selection(result)
}
func PublicRepo(raw, path, host string) bool {
	var v C.uint64_t
	return bool(C.vive_sm_public_repo(ptr(raw), C.size_t(len(raw)), ptr(path), C.size_t(len(path)), ptr(host), C.size_t(len(host)), &v)) && v == 1
}
func Target(prior, fresh, oldBay, bay string, count int, adding bool) (valid, revoke bool) {
	var add, result C.uint64_t
	if adding {
		add = 1
	}
	if !C.vive_sm_edit_target(ptr(prior), C.size_t(len(prior)), ptr(fresh), C.size_t(len(fresh)), ptr(oldBay), C.size_t(len(oldBay)), ptr(bay), C.size_t(len(bay)), C.uint64_t(count), add, &result) {
		return false, false
	}
	return result != 0, result == 2
}
