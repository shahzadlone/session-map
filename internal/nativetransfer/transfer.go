// Package nativetransfer exposes the Vive cold-transfer review state machine.
package nativetransfer

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#include "api.h"
*/
import "C"
import "unsafe"

func ptr(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }
func size(s string) C.size_t  { return C.size_t(len(s)) }
func bit(b bool) C.uint64_t {
	if b {
		return 1
	}
	return 0
}

func Operation(verb string, count int, key, archive, path, fork, prefix, owner string) int {
	var r C.uint64_t
	if !bool(C.vive_sm_transfer_operation(ptr(verb), size(verb), C.uint64_t(count), bit(key != ""), bit(archive != ""), bit(path != ""), bit(fork != ""), bit(prefix != ""), bit(owner != ""), &r)) {
		return 0
	}
	return int(r)
}
func Next(op, state int, apply, confirmed bool) int {
	var r C.uint64_t
	if !bool(C.vive_sm_transfer_next(C.uint64_t(op), C.uint64_t(state), bit(apply), bit(confirmed), &r)) {
		return 0
	}
	return int(r)
}
func Accept(op int, kind string, ids bool, archive, declared, owner string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_transfer_accept(C.uint64_t(op), ptr(kind), size(kind), bit(ids), ptr(archive), size(archive), ptr(declared), size(declared), ptr(owner), size(owner), &r)) && r != 0
}
func Source(op int, phase, parent, previous, owner, local, dest string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_transfer_source(C.uint64_t(op), ptr(phase), size(phase), ptr(parent), size(parent), ptr(previous), size(previous), ptr(owner), size(owner), ptr(local), size(local), ptr(dest), size(dest), &r)) && r != 0
}
