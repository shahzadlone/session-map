package nativethread

// #include "api.h"
import "C"

import (
	"errors"
	"unsafe"
)

// Inventory provides backing memory only. Native code owns the layout, set
// updates, deduplication, and sorted enumeration of missing attachment IDs.
type Inventory struct{ slab []byte }

func bytesPtr(b []byte) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(b))) }

func (s *Inventory) grow(need C.uint64_t) error {
	if uint64(need) > uint64(^uint(0)>>1) {
		return errors.New("OMP blob inventory is too large")
	}
	grown := make([]byte, int(need))
	copy(grown, s.slab)
	s.slab = grown
	return nil
}

func (s *Inventory) Packed(key string) error {
	for {
		var need C.uint64_t
		if !bool(C.vive_sm_thread_inventory_add(bytesPtr(s.slab), C.size_t(len(s.slab)), ptr(key), size(key), 1, &need)) {
			return errors.New("invalid OMP blob inventory record")
		}
		if need == 0 {
			return nil
		}
		if err := s.grow(need); err != nil {
			return err
		}
	}
}

func (s *Inventory) Scan(p []byte) (int, error) {
	consumed := 0
	for {
		var n, need C.uint64_t
		rest := p[consumed:]
		if !bool(C.vive_sm_thread_scan(bytesPtr(rest), C.size_t(len(rest)), bytesPtr(s.slab), C.size_t(len(s.slab)), &n, &need)) {
			return 0, errors.New("cannot scan OMP journal blob references")
		}
		consumed += int(n)
		if need == 0 {
			return consumed, nil
		}
		if err := s.grow(need); err != nil {
			return 0, err
		}
	}
}

func (s *Inventory) Missing() ([]string, error) {
	var data []byte
	var size C.uint64_t
	for {
		if !bool(C.vive_sm_thread_inventory_missing(bytesPtr(s.slab), C.size_t(len(s.slab)), bytesPtr(data), C.size_t(len(data)), &size)) {
			return nil, errors.New("invalid OMP blob inventory")
		}
		if uint64(size) > uint64(^uint(0)>>1) {
			return nil, errors.New("OMP blob report is too large")
		}
		if int(size) == len(data) {
			break
		}
		data = make([]byte, int(size))
	}
	result := make([]string, len(data)/64)
	for i := range result {
		// Vive has finished writing. The caller gets immutable views of this
		// report, independent of later updates to the inventory slab.
		result[i] = unsafe.String(&data[64*i], 64)
	}
	return result, nil
}
