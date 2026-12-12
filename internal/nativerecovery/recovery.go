// Package nativerecovery marshals Bay observations into the checked recovery policy.
package nativerecovery

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#cgo noescape vive_sm_recovery_local
#cgo nocallback vive_sm_recovery_local
#cgo noescape vive_sm_recovery_classify
#cgo nocallback vive_sm_recovery_classify
#cgo noescape vive_sm_recovery_historical
#cgo nocallback vive_sm_recovery_historical
#cgo noescape vive_sm_recovery_inventory
#cgo nocallback vive_sm_recovery_inventory
#cgo noescape vive_sm_recovery_registry_row
#cgo nocallback vive_sm_recovery_registry_row
#include "api.h"
*/
import "C"
import (
	"github.com/shahzadlone/session-map/internal/nativetree"
	"unsafe"
)

func ptr(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }
func size(s string) C.size_t  { return C.size_t(len(s)) }
func bit(b bool) C.uint64_t {
	if b {
		return 1
	}
	return 0
}

func Inventory(kind, destination string, count int) bool {
	return bool(C.vive_sm_recovery_inventory(ptr(kind), size(kind), ptr(destination), size(destination), C.uint64_t(count), bit(nativetree.EntryID(destination))))
}

type RegistryRow struct {
	Profile     string `json:"profile"`
	ID          string `json:"id"`
	Phase       string `json:"phase"`
	Owner       string `json:"owner"`
	Generation  uint64 `json:"generation"`
	Destination string `json:"destination,omitempty"`
}

func (r RegistryRow) Valid() bool {
	return nativetree.BayID(r.ID) && bool(C.vive_sm_recovery_registry_row(ptr(r.Phase), size(r.Phase), ptr(r.Owner), size(r.Owner), ptr(r.Destination), size(r.Destination), C.uint64_t(r.Generation), bit(nativetree.EntryID(r.Owner)), bit(nativetree.EntryID(r.Destination))))
}

type Plan struct {
	Version    int    `json:"version"`
	ID         string `json:"id"`
	Phase      string `json:"phase"`
	Owner      string `json:"owner"`
	Generation uint64 `json:"generation"`
	Runtime    string `json:"runtime"`
	Decision   string `json:"decision"`
	Reason     string `json:"reason"`
}

func Local(row RegistryRow, p Plan) uint64 {
	var v C.uint64_t
	if !nativetree.EntryID(row.Owner) || (row.Destination != "" && !nativetree.EntryID(row.Destination)) {
		return 0
	}
	if !C.vive_sm_recovery_local(C.uint64_t(p.Version), ptr(row.ID), size(row.ID), ptr(p.ID), size(p.ID), ptr(p.Owner), size(p.Owner), ptr(row.Owner), size(row.Owner), ptr(p.Phase), size(p.Phase), ptr(row.Phase), size(row.Phase), ptr(p.Runtime), size(p.Runtime), ptr(p.Decision), size(p.Decision), ptr(p.Reason), size(p.Reason), ptr(row.Destination), size(row.Destination), C.uint64_t(p.Generation), C.uint64_t(row.Generation), &v) {
		return 0
	}
	return uint64(v)
}

func Historical(state uint64, previous, phase, destination, owner, movedTo string, oldGeneration, generation uint64) uint64 {
	var v C.uint64_t
	if !C.vive_sm_recovery_historical(C.uint64_t(state), ptr(previous), size(previous), ptr(phase), size(phase), ptr(destination), size(destination), ptr(owner), size(owner), ptr(movedTo), size(movedTo), C.uint64_t(oldGeneration), C.uint64_t(generation), &v) {
		return 0
	}
	return uint64(v)
}

func Classify(local uint64, backup, recipe, move bool, peer uint64, owner, destination, movedTo, peerOwner string, generation, peerGeneration uint64) uint64 {
	var v C.uint64_t
	if !C.vive_sm_recovery_classify(C.uint64_t(local), bit(backup), bit(recipe), bit(move), C.uint64_t(peer), ptr(owner), size(owner), ptr(destination), size(destination), ptr(movedTo), size(movedTo), ptr(peerOwner), size(peerOwner), C.uint64_t(generation), C.uint64_t(peerGeneration), &v) {
		return 0
	}
	return uint64(v)
}
