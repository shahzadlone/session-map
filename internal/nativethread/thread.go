// Package nativethread marshals length-delimited spans into the Vive thread library.
package nativethread

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#include "api.h"
*/
import "C"

import (
	"archive/tar"
	"unicode/utf8"
	"unsafe"
)

func ptr(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }
func size(s string) C.size_t  { return C.size_t(len(s)) }
func flag(b bool) C.uint64_t {
	if b {
		return 1
	}
	return 0
}

func Journal(path string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_thread_journal(ptr(path), size(path), &r)) && r != 0
}

const (
	HeaderInvalid = iota
	HeaderTitle
	HeaderSession
)

func Header(row int, kind, id, cwd string) int {
	var r C.uint64_t
	if !bool(C.vive_sm_thread_header(C.uint64_t(row), ptr(kind), size(kind), ptr(id), size(id), ptr(cwd), size(cwd), &r)) {
		return HeaderInvalid
	}
	return int(r)
}

const (
	Invalid = iota
	Help
	List
	Bind
	Pack
	Unpack
	CheckApproval
)

func Request(command string, args []string) int {
	var a [3]string
	copy(a[:], args)
	var r C.uint64_t
	if !bool(C.vive_sm_thread_request(ptr(command), size(command), C.uint64_t(len(args)), ptr(a[0]), size(a[0]),
		ptr(a[1]), size(a[1]), ptr(a[2]), size(a[2]), &r)) {
		return Invalid
	}
	return int(r)
}

func LocalEntry(kind string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_thread_local_entry(ptr(kind), size(kind), &r)) && r != 0
}

func Authorization(local bool, id, dir string, argv []string) bool {
	var args [5]string
	copy(args[:], argv)
	var r C.uint64_t
	return bool(C.vive_sm_thread_authorization(flag(local), C.uint64_t(len(argv)), ptr(id), size(id), ptr(dir), size(dir),
		ptr(args[0]), size(args[0]), ptr(args[1]), size(args[1]), ptr(args[2]), size(args[2]),
		ptr(args[3]), size(args[3]), ptr(args[4]), size(args[4]), &r)) && r != 0
}

func SameBinding(oldID, oldDir, oldExe, oldPath, id, dir, exe, path string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_thread_same_binding(ptr(oldID), size(oldID), ptr(oldDir), size(oldDir),
		ptr(oldExe), size(oldExe), ptr(oldPath), size(oldPath), ptr(id), size(id), ptr(dir), size(dir),
		ptr(exe), size(exe), ptr(path), size(path), &r)) && r != 0
}

const (
	WrongID = iota
	WrongCWD
	SameID
	Fork
)

func SessionResult(importing bool, expected, actual, approved, canonical, journalDir string) int {
	var r C.uint64_t
	if !bool(C.vive_sm_thread_session_result(flag(importing), ptr(expected), size(expected), ptr(actual), size(actual),
		ptr(approved), size(approved), ptr(canonical), size(canonical), ptr(journalDir), size(journalDir), &r)) {
		return WrongID
	}
	return int(r)
}

func PackedID(expected, actual string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_thread_packed_id(ptr(expected), size(expected), ptr(actual), size(actual), &r)) && r != 0
}

func ManifestID(version int, expected, actual string) bool {
	var r C.uint64_t
	return bool(C.vive_sm_thread_manifest_id(C.uint64_t(version), ptr(expected), size(expected), ptr(actual), size(actual), &r)) && r != 0
}

const (
	Ignore = iota
	Manifest
	Blob
	Session
	Artifact
	BadType
	BadName
	BadManifest
	BadJournal
)

func Member(h *tar.Header, manifestSeen, journalSeen bool) int {
	kind := C.uint64_t(2)
	switch h.Typeflag {
	case tar.TypeReg:
		kind = 0
	case tar.TypeDir:
		kind = 1
	}
	var r C.uint64_t
	if !bool(C.vive_sm_thread_member(kind, flag(utf8.ValidString(h.Name)), flag(manifestSeen), flag(journalSeen),
		C.uint64_t(h.Size), ptr(h.Name), size(h.Name), &r)) {
		return BadName
	}
	return int(r)
}

func ResultPath(output []byte) string {
	var n C.uint64_t
	if !bool(C.vive_sm_thread_result_path((*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(output))), C.size_t(len(output)), &n)) {
		return ""
	}
	return string(output[:int(n)])
}
