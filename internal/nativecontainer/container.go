// Package nativecontainer marshals Podman/OCI observations for the Vive policy.
package nativecontainer

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#include "api.h"
*/
import "C"

import (
	"encoding/binary"
	"unsafe"
)

// Record fields are unsigned little-endian 64-bit counts, byte flags, and
// length-delimited strings. No text value (including NUL) is a delimiter.
type Record []byte

func (r *Record) Count(n int) { *r = binary.LittleEndian.AppendUint64(*r, uint64(n)) }

func (r *Record) Text(values ...string) {
	for _, value := range values {
		r.Count(len(value))
		*r = append(*r, value...)
	}
}

func (r *Record) Flags(values ...bool) {
	for _, value := range values {
		var b byte
		if value {
			b = 1
		}
		*r = append(*r, b)
	}
}

func (r *Record) OptionalFlags(values ...*bool) {
	for _, value := range values {
		if value == nil {
			*r = append(*r, 2)
		} else {
			r.Flags(*value)
		}
	}
}

func (r *Record) OptionalText(value *string) {
	r.Flags(value != nil)
	if value == nil {
		r.Text("")
	} else {
		r.Text(*value)
	}
}

// Vector is one field containing a sequence of length-delimited arguments.
func (r *Record) Vector(args []string) {
	at := len(*r)
	r.Count(0)
	r.Text(args...)
	binary.LittleEndian.PutUint64((*r)[at:], uint64(len(*r)-at-8))
}

func text(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }
func span(b []byte) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(b))) }

func verdict(ok C.bool, value C.uint64_t) int {
	if !ok {
		return -1
	}
	return int(value)
}

func AbsoluteDir(path string) bool {
	var v C.uint64_t
	return bool(C.vive_sm_container_absolute_dir(text(path), C.size_t(len(path)), &v)) && v == 1
}

func ApprovalVolume(name, dest string) bool {
	var v C.uint64_t
	return bool(C.vive_sm_container_approval_volume(text(name), C.size_t(len(name)), text(dest), C.size_t(len(dest)), &v)) && v == 1
}

func Engine(r Record) int {
	var v C.uint64_t
	ok := C.vive_sm_container_engine(span(r), C.size_t(len(r)), &v)
	return verdict(ok, v)
}

func Inspect(r Record) (reason, action int) {
	var why, next C.uint64_t
	if !bool(C.vive_sm_container_inspect(span(r), C.size_t(len(r)), &why, &next)) {
		return -1, 0
	}
	return int(why), int(next)
}

func Process(r Record) int {
	var v C.uint64_t
	ok := C.vive_sm_container_process(span(r), C.size_t(len(r)), &v)
	return verdict(ok, v)
}

func Namespaces(r Record) int {
	var v C.uint64_t
	ok := C.vive_sm_container_namespaces(span(r), C.size_t(len(r)), &v)
	return verdict(ok, v)
}

func Mounts(r Record, actions []byte) int {
	var v C.uint64_t
	ok := C.vive_sm_container_oci_mounts(span(r), C.size_t(len(r)), span(actions), C.size_t(len(actions)), &v)
	return verdict(ok, v)
}

func Volume(r Record) bool {
	var v C.uint64_t
	return bool(C.vive_sm_container_volume(span(r), C.size_t(len(r)), &v)) && v == 1
}

func Storage(r Record) int {
	var v C.uint64_t
	ok := C.vive_sm_container_storage(span(r), C.size_t(len(r)), &v)
	return verdict(ok, v)
}

func Layer(r Record) int {
	var v C.uint64_t
	ok := C.vive_sm_container_layer(span(r), C.size_t(len(r)), &v)
	return verdict(ok, v)
}

func Lower(path, graph string) bool {
	var v C.uint64_t
	return bool(C.vive_sm_container_lower(text(path), C.size_t(len(path)), text(graph), C.size_t(len(graph)), &v)) && v == 1
}

func ExternalMount(mount, path, volumeRoot string) bool {
	var v C.uint64_t
	ok := C.vive_sm_container_external_mount(text(mount), C.size_t(len(mount)), text(path), C.size_t(len(path)), text(volumeRoot), C.size_t(len(volumeRoot)), &v)
	return !bool(ok) || v != 0
}
