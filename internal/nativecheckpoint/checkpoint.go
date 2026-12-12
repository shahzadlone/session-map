// Package nativecheckpoint projects Bay's local autosave journal into safe status classes.
package nativecheckpoint

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#cgo noescape vive_sm_checkpoint_classify
#cgo nocallback vive_sm_checkpoint_classify
#include "api.h"
*/
import "C"

import (
	"errors"
	"unsafe"

	"github.com/shahzadlone/session-map/internal/nativetree"
)

type Receipt struct {
	Status string `json:"status"`
	Bundle string `json:"bundle_sha256"`
	URL    string `json:"url"`
	Ref    string `json:"ref"`
}

type Journal struct {
	Sequence    *uint64  `json:"sequence"`
	Publication string   `json:"publication"`
	Bundle      string   `json:"bundle_sha256"`
	URL         string   `json:"url"`
	Ref         string   `json:"ref"`
	Last        *Receipt `json:"last_confirmed"`
}

type Push uint64

const (
	None Push = iota
	Current
	Earlier
)

func flag(x bool) C.uint64_t {
	if x {
		return 1
	}
	return 0
}

func text(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }

func (j *Journal) Classify() (string, Push, error) {
	invalid := errors.New("invalid Bay autosave journal; checkpoint status unknown")
	if j.Sequence == nil {
		return "", None, invalid
	}
	last := j.Last
	if last == nil {
		last = &Receipt{}
	}
	var bundle C.uint64_t
	if j.Bundle != "" {
		bundle = 2 - flag(nativetree.Digest(j.Bundle))
	}
	var capture, push C.uint64_t
	ok := C.vive_sm_checkpoint_classify(C.uint64_t(*j.Sequence), text(j.Publication), C.size_t(len(j.Publication)), bundle,
		flag(j.URL != ""), flag(j.Ref != ""), flag(j.Last != nil), text(last.Status), C.size_t(len(last.Status)),
		flag(nativetree.Digest(last.Bundle)), flag(last.URL != ""), flag(last.Ref != ""),
		flag(last.Bundle == j.Bundle), flag(last.URL == j.URL), flag(last.Ref == j.Ref), &capture, &push)
	labels := [...]string{"", "never-captured", "local-only", "strict-off", "not-attempted", "attempted-unconfirmed", "confirmed"}
	if !ok || capture == 0 || uint64(capture) >= uint64(len(labels)) {
		return "", None, invalid
	}
	return labels[capture], Push(push), nil
}
