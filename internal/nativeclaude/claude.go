// Package nativeclaude exposes the pinned Vive Claude Code transcript policy.
package nativeclaude

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#include "api.h"
*/
import "C"

import "unsafe"

func ptr(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }
func n(s string) C.size_t { return C.size_t(len(s)) }
func bit(b bool) C.uint64_t {
	if b { return 1 }; return 0
}

func Filename(filename, id string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_claude_filename_ok(ptr(filename), n(filename), ptr(id), n(id), &r)) && r == 1
}

func Block(role, kind string, nested bool) int {
	var r C.uint64_t
	if !bool(C.vive_sm_claude_block(ptr(role), n(role), ptr(kind), n(kind), bit(nested), &r)) { return 0 }; return int(r)
}

func Layout(cwd, bucket, filename, id string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_claude_layout(ptr(cwd), n(cwd), ptr(bucket), n(bucket), ptr(filename), n(filename), ptr(id), n(id), &r)) && r == 1
}

const (
	Unsupported = iota
	Metadata
	Message
	Chained
)

func Record(kind, id, cwd, expected, first, mid, role, version string, mainline, parentOK bool) int {
	var r C.uint64_t
	if !bool(C.vive_sm_claude_record(ptr(kind), n(kind), ptr(id), n(id), ptr(cwd), n(cwd), ptr(expected), n(expected), ptr(first), n(first), ptr(mid), n(mid), ptr(role), n(role), ptr(version), n(version), bit(mainline), bit(parentOK), &r)) { return Unsupported }; return int(r)
}

func Field(nested bool, key string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_claude_field(bit(nested), ptr(key), n(key), &r)) && r == 1
}

func Authorization(local bool, harness, omp, path, boundID, actualID, dir, canonical, recorded string, argv []string) bool {
	if len(argv) != 5 { return false }
	e, m, v, f, p := argv[0], argv[1], argv[2], argv[3], argv[4]
	var r C.uint64_t
	return bool(C.vive_sm_claude_authorization(C.uint64_t(len(argv)), bit(local), ptr(harness), n(harness), ptr(omp), n(omp), ptr(e), n(e), ptr(m), n(m), ptr(v), n(v), ptr(f), n(f), ptr(p), n(p), ptr(path), n(path), ptr(boundID), n(boundID), ptr(actualID), n(actualID), ptr(dir), n(dir), ptr(canonical), n(canonical), ptr(recorded), n(recorded), &r)) && r == 1
}

const (
	Pack = 1
	Unpack = 2
)

func Request(args []string) int {
	if len(args) < 3 { return 0 }; var r C.uint64_t
	if !bool(C.vive_sm_claude_request(C.uint64_t(len(args)), ptr(args[0]), n(args[0]), ptr(args[2]), n(args[2]), &r)) { return 0 }; return int(r)
}

var Prefix = func() string {
	var dst [32]byte
	var n C.uint64_t
	if !bool(C.vive_sm_claude_prefix((*C.uint8_t)(unsafe.Pointer(&dst[0])), C.size_t(len(dst)), &n)) { panic("invalid static Claude bundle prefix") }
	return string(dst[:n])
}()

func ImportOK(expected, actual []byte, checkout, recorded string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_claude_import_ok((*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(expected))), C.size_t(len(expected)), (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(actual))), C.size_t(len(actual)), ptr(checkout), n(checkout), ptr(recorded), n(recorded), &r)) && r == 1
}

func Limits() (int64, int, int) {
	var j, l, rows C.uint64_t
	if !bool(C.vive_sm_claude_limits(&j, &l, &rows)) { panic("invalid static Claude limits") }; return int64(j), int(l), int(rows)
}
