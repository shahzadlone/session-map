// Package nativeentry exposes the same Vive entry point used by POSIX main.
package nativeentry

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#include "api.h"
*/
import "C"

import "unsafe"

func Run(ctx uintptr, count int, wire []byte) bool {
	var result C.uint64_t
	ok := C.vive_sm_entry(C.uint64_t(ctx), C.uint64_t(count), (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(wire))), C.size_t(len(wire)), &result)
	return bool(ok) && result == 1
}
