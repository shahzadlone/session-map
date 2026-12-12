// Package nativeimportmap bridges v1 map observations to the Vive batch merger.
package nativeimportmap

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#cgo noescape vive_sm_import_registry_row
#cgo nocallback vive_sm_import_registry_row
#include "api.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

const (
	Shareable byte = 1 << iota
	Present
	Identical
	BayOccupied
	PrivateAuthority
)

// Classify transforms facts into append flags only on success.
func Classify(current int, facts []byte) (int, error) {
	var problem, additions C.uint64_t
	if !bool(C.vive_sm_import_classify(C.uint64_t(current), (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(facts))), C.size_t(len(facts)), &problem, &additions)) {
		return 0, errors.New("native import classification failed")
	}
	if problem != 0 {
		reasons := [...]string{"", "import accepts only group and bay entries", "existing entry ID has different metadata", "Bay ID already has another map identity", "new entry ID has stale machine-local authority", "merged tree exceeds 10000 entries"}
		return 0, fmt.Errorf("candidate entry %d: %s", int(problem/8)+1, reasons[problem%8])
	}
	return int(additions), nil
}

func bit(b bool) C.uint64_t {
	if b {
		return 1
	}
	return 0
}

// RegistryRow admits only valid enrolled project identities. A true return
// retains the complete original map entry, regardless of preferred parent.
func RegistryRow(version int, idOK, ownerOK bool, generation uint64, duplicate, mapped bool, phase string) (bool, error) {
	var action C.uint64_t
	if !bool(C.vive_sm_import_registry_row(C.uint64_t(version), bit(idOK), bit(ownerOK), C.uint64_t(generation), bit(duplicate), bit(mapped),
		(*C.uint8_t)(unsafe.Pointer(unsafe.StringData(phase))), C.size_t(len(phase)), &action)) || action == 0 {
		return false, errors.New("malformed or duplicate Bay project registration")
	}
	return action == 1, nil
}

func Publish(applying, matches bool, additions int) (bool, error) {
	var action C.uint64_t
	if !bool(C.vive_sm_import_publication(bit(applying), bit(matches), C.uint64_t(additions), &action)) {
		return false, errors.New("native import publication decision failed")
	}
	if action == 2 {
		return false, errors.New("import preview digest no longer matches; review the batch again")
	}
	return action == 1, nil
}
