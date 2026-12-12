// Package nativerecipe binds the Vive recipe controller to invocation-local I/O.
package nativerecipe

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#include "api.h"
#include "host.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"runtime/cgo"
	"unsafe"
)

// Approval is the machine-local record, never part of a portable map.
type Approval struct {
	Path   string `json:"path"`
	Digest string `json:"sha256"`
	Repo   string `json:"repo"`
	Bay    string `json:"bay_id"`
}

type Mode uint64

const (
	Set Mode = 1 + iota
	Bind
	Enroll
	Revoke
)

type Request struct {
	Mode                    Mode
	Count                   int
	Clear                   bool
	Kind, Bay, Repo, Digest string
	OldRepo, OldDigest      string
}

type Effect uint64

const (
	LoadBindings Effect = 1 + iota
	HasBinding
	DeleteBinding
	SaveBindings
	PublicRepo
	ValidDigest
	SetMetadata
	SaveMap
	AbsolutePath
	OpenRegular
	FileSize
	ReadBytes
	CheckFingerprint
	RecipeVersion
	ValidImage
	RecordApproval
	ReloadTarget
	CurrentApproval
	ShownApproval
	Registered
	Snapshot
	RunBay
	PriorState
)

type Service func(Effect, uint64) (uint64, error)
type call struct {
	serve Service
	err   error
}

//export sm_recipe_effect
func sm_recipe_effect(handle, op, arg C.uint64_t) C.uint64_t {
	c := cgo.Handle(handle).Value().(*call)
	n, err := c.serve(Effect(op), uint64(arg))
	if err != nil {
		c.err = err
		return 0
	}
	return C.uint64_t(n + 1)
}

func data(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }
func size(s string) C.size_t   { return C.size_t(len(s)) }
func bit(b bool) C.uint64_t {
	if b {
		return 1
	}
	return 0
}

func Run(r Request, serve Service) error {
	c := &call{serve: serve}
	h := cgo.NewHandle(c)
	defer h.Delete()
	var problem C.uint64_t
	ok := C.vive_sm_recipe_workflow(C.uint64_t(h), C.uint64_t(r.Mode), C.uint64_t(r.Count), bit(r.Clear),
		data(r.Kind), size(r.Kind), data(r.Repo), size(r.Repo), data(r.Digest), size(r.Digest),
		data(r.OldRepo), size(r.OldRepo), data(r.OldDigest), size(r.OldDigest), &problem)
	if c.err != nil {
		return c.err
	}
	if !ok {
		return errors.New("native recipe workflow refused")
	}
	switch problem {
	case 0:
		return nil
	case 1:
		return errors.New("usage: recipe (--repo HTTPS_URL --digest SHA256 | --clear) ENTRY")
	case 2:
		return errors.New("expected a Bay entry ID")
	case 3:
		return errors.New("usage: bind-recipe ENTRY /absolute/reviewed.json (set portable recipe first)")
	case 4:
		return errors.New("fresh enrollment requires a Bay leaf with a pinned recipe")
	case 5:
		return errors.New("portable recipe changed; review and bind again")
	case 6:
		return errors.New("no matching approval for this Bay ID, repo and recipe digest; use bind-recipe")
	case 7:
		return errors.New("reviewed recipe path must be absolute")
	case 8:
		return errors.New("recipe must be a regular file of at most 64 KiB")
	case 9:
		return errors.New("reviewed recipe bytes do not match the pinned SHA-256")
	case 10:
		return errors.New("reviewed v1 Bay recipe must pin an image digest")
	case 11:
		return fmt.Errorf("Bay project %q is already registered; restore/repair it instead of enrolling", r.Bay)
	case 12:
		return errors.New("known recovery or peer evidence: inspect recovery status; use a different project identity for a fresh checkout")
	default:
		return fmt.Errorf("unknown native recipe diagnosis %d", problem)
	}
}

func Matches(kind, bay, repo, digest string, a *Approval) bool {
	present := bit(a != nil)
	if a == nil {
		a = &Approval{}
	}
	var yes C.uint64_t
	return bool(C.vive_sm_recipe_matches(data(kind), size(kind), data(bay), size(bay), data(repo), size(repo), data(digest), size(digest),
		data(a.Bay), size(a.Bay), data(a.Repo), size(a.Repo), data(a.Digest), size(a.Digest), present, &yes)) && yes == 1
}

func SameApproval(a, shown *Approval) bool {
	present := bit(a != nil && shown != nil)
	if a == nil {
		a = &Approval{}
	}
	if shown == nil {
		shown = &Approval{}
	}
	var yes C.uint64_t
	return bool(C.vive_sm_recipe_same_approval(data(a.Path), size(a.Path), data(a.Bay), size(a.Bay), data(a.Repo), size(a.Repo), data(a.Digest), size(a.Digest),
		data(shown.Path), size(shown.Path), data(shown.Bay), size(shown.Bay), data(shown.Repo), size(shown.Repo), data(shown.Digest), size(shown.Digest), present, &yes)) && yes == 1
}

func Fingerprint(pin string, hash *[32]byte) bool {
	var yes C.uint64_t
	return bool(C.vive_sm_recipe_fingerprint(data(pin), size(pin), (*C.uint8_t)(unsafe.Pointer(hash)), C.size_t(len(hash)), &yes)) && yes == 1
}
