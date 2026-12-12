// Package nativecodex marshals observations to the pinned Vive rollout policy.
package nativecodex

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#include "api.h"
*/
import "C"

import "unsafe"

func p(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }
func n(s string) C.size_t   { return C.size_t(len(s)) }
func flag(b bool) C.uint64_t {
	if b {
		return 1
	}
	return 0
}

func Header(kind, id, cwd, mode string, independent, required bool) bool {
	var r C.uint64_t
	return bool(C.vive_sm_codex_header(p(kind), n(kind), p(id), n(id), p(cwd), n(cwd), p(mode), n(mode), flag(independent), flag(required), &r)) && r != 0
}
func Filename(name, id string, calendar bool) bool {
	var r C.uint64_t
	return bool(C.vive_sm_codex_filename(p(name), n(name), p(id), n(id), flag(calendar), &r)) && r != 0
}
func Lookup(active bool, count int, selected bool, index int, approved, actual, dir, cwd string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_codex_lookup(flag(active), C.uint64_t(count), flag(selected), C.uint64_t(index), p(approved), n(approved), p(actual), n(actual), p(dir), n(dir), p(cwd), n(cwd), &r)) && r != 0
}
func Request(args []string) int {
	var a [3]string
	copy(a[:], args)
	var r C.uint64_t
	if !bool(C.vive_sm_codex_request(C.uint64_t(len(args)), p(a[0]), n(a[0]), p(a[1]), n(a[1]), p(a[2]), n(a[2]), &r)) {
		return 0
	}
	return int(r)
}

var Prefix = func() string {
	var dst [32]byte
	for i := range dst {
		var value C.uint64_t
		if !bool(C.vive_sm_codex_prefix(C.uint64_t(i), &value)) {
			break
		}
		if value == 0 {
			return string(dst[:i])
		}
		dst[i] = byte(value)
	}
	panic("invalid Codex bundle prefix")
}()

func Eligible(version, requirements string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_codex_eligible(p(version), n(version), p(requirements), n(requirements), &r)) && r != 0
}
func Importable(active bool, candidates, index int) bool {
	var r C.uint64_t
	return bool(C.vive_sm_codex_importable(flag(active), C.uint64_t(candidates), C.uint64_t(index), &r)) && r != 0
}
func Message(paged, canonical bool, kind, subtype, role, item string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_codex_message(flag(paged), flag(canonical), p(kind), n(kind), p(subtype), n(subtype), p(role), n(role), p(item), n(item), &r)) && r != 0
}
func Row(kind string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_codex_row(p(kind), n(kind), &r)) && r != 0
}
