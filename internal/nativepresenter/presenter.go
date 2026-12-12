// Package nativepresenter evaluates presenter authority over length-delimited bytes.
package nativepresenter

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#include "api.h"
*/
import "C"

import "unsafe"

// The compiled procedures borrow the inputs, never modify or retain them.
func data(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }
func size(s string) C.size_t   { return C.size_t(len(s)) }
func bit(b bool) C.uint64_t {
	if b {
		return 1
	}
	return 0
}

// SavedBackend returns 0 for an invalid/changed binding, 1 for Herdr, 2 for Rex.
func SavedBackend(provider, socket, session, block, instance, terminal, kind, bay, currentKind, currentBay string) uint64 {
	var v C.uint64_t
	if !C.vive_sm_presenter_saved(data(provider), size(provider), data(socket), size(socket),
		data(session), size(session), data(block), size(block), data(instance), size(instance), data(terminal), size(terminal),
		data(kind), size(kind), data(bay), size(bay), data(currentKind), size(currentKind), data(currentBay), size(currentBay), &v) {
		return 0
	}
	return uint64(v)
}

func SameBinding(recorded, current string) bool {
	var v C.uint64_t
	return bool(C.vive_sm_presenter_same_binding(data(recorded), size(recorded), data(current), size(current), &v)) && v == 1
}

func SamePeer(recorded, actual string) bool {
	var v C.uint64_t
	return bool(C.vive_sm_presenter_peer(data(recorded), size(recorded), data(actual), size(actual), &v)) && v == 1
}

func StartTime(boot string, stat []byte) (uint64, bool) {
	var v C.uint64_t
	if !C.vive_sm_presenter_start_time(data(boot), size(boot), (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(stat))), C.size_t(len(stat)), &v) {
		return 0, false
	}
	return uint64(v), true
}

const (
	PaneRefused = iota
	PaneTerminalChanged
	PaneVerified
)

func PaneReply(id, tag, target, pane, recorded, terminal string, hasError, cleanTerminal bool) int {
	var v C.uint64_t
	if !C.vive_sm_presenter_pane_reply(data(id), size(id), data(tag), size(tag), data(target), size(target),
		data(pane), size(pane), data(recorded), size(recorded), data(terminal), size(terminal), bit(hasError), bit(cleanTerminal), &v) {
		return PaneRefused
	}
	return int(v)
}

func Activity(activity string, requireFocus, focused bool) (string, bool) {
	var v C.uint64_t
	if !C.vive_sm_presenter_observation(data(activity), size(activity), bit(requireFocus), bit(focused), &v) || v == 0 {
		return "", false
	}
	if v == 1 {
		return "unknown", true
	}
	return activity, true
}

const (
	RexRefused = iota
	RexInspect
	RexFocus
)

func RexPermit(session, block, recorded, selectedSession, selectedBlock, actual, described, placement string, focus bool) int {
	var v C.uint64_t
	if !C.vive_sm_presenter_rex_reply(data(session), size(session), data(block), size(block), data(recorded), size(recorded),
		data(selectedSession), size(selectedSession), data(selectedBlock), size(selectedBlock), data(actual), size(actual),
		data(described), size(described), data(placement), size(placement), bit(focus), &v) {
		return RexRefused
	}
	return int(v)
}
