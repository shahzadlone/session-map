// Package nativeplan calls the Vive-compiled routing policy.
package nativeplan

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#cgo noescape vive_sm_plan_decide
#cgo nocallback vive_sm_plan_decide
#cgo noescape vive_sm_plan_observe_bay
#cgo nocallback vive_sm_plan_observe_bay
#include "api.h"
*/
import "C"

func ObserveBay(runtime, decision int) (int, bool) {
	var state C.uint64_t
	ok := C.vive_sm_plan_observe_bay(C.uint64_t(runtime), C.uint64_t(decision), &state)
	return int(state), bool(ok)
}

func Decide(kind, state int, approved bool) (int, bool) {
	var approval, action C.uint64_t
	if approved {
		approval = 1
	}
	ok := C.vive_sm_plan_decide(C.uint64_t(kind), C.uint64_t(state), approval, &action)
	return int(action), bool(ok)
}
