// Package nativeprofile classifies local Bay plan and registry observations.
package nativeprofile

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#cgo noescape vive_sm_profile_classify
#cgo nocallback vive_sm_profile_classify
#include "api.h"
*/
import "C"

import (
	"errors"
	"unsafe"

	_ "github.com/shahzadlone/session-map/internal/nativetree" // digest and project/channel syntax
)

func ptr(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }

func Classify(version int, planned bool, expected, id, selection, applied, resolved, network, mode, image string) (string, string, error) {
	var plan, kind, state C.uint64_t
	if planned {
		plan = 1
	}
	ok := C.vive_sm_profile_classify(C.uint64_t(version), plan, ptr(expected), C.size_t(len(expected)), ptr(id), C.size_t(len(id)),
		ptr(selection), C.size_t(len(selection)), ptr(applied), C.size_t(len(applied)), ptr(resolved), C.size_t(len(resolved)),
		ptr(network), C.size_t(len(network)), ptr(mode), C.size_t(len(mode)), ptr(image), C.size_t(len(image)), &kind, &state)
	kinds := [...]string{"", "none", "pinned", "following"}
	states := [...]string{"", "no-profile", "observed-only", "unresolved", "pending-cold-open", "matches-recorded-application"}
	if !ok || kind == 0 || kind >= C.uint64_t(len(kinds)) || state == 0 || state >= C.uint64_t(len(states)) {
		return "", "", errors.New("invalid local Bay profile, network, entry mode, or project identity evidence")
	}
	return kinds[kind], states[state], nil
}
