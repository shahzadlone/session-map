// Package nativeedit runs the portable mutation and machine authorization workflows.
package nativeedit

// #cgo CFLAGS: -I${SRCDIR}/../viveruntime
// #include "api.h"
// #include "host.h"
import "C"

import (
	"errors"
	"runtime/cgo"
	"unsafe"

	"github.com/shahzadlone/session-map/internal/nativeapp"
)

type Operation uint64

const (
	Refuse Operation = iota
	SetRecipe
	FindEntry
	BindRecipe
	GroupParent
	TargetTransition
	AddEntry
	ReadFolders
	PreviewFolders
	AddFolder
	Rename
	Reparent
	StageRevocation
	Retarget
	HasChildren
	Remove
	LoadBindings
	Unbind
	ResolveDirectory
	Executable
	BindingText
	Bind
	SetRank
)

const (
	Usage = iota
	BadParent
	NonemptyGroup
	NotLocal
	NotBound
	NotDirectory
	NotExecutable
	BadBindingText
)

type Service func(Operation, uint64) (uint64, error)

type call struct {
	service Service
	err     error
}

//export sm_edit_effect
func sm_edit_effect(handle, op, arg C.uint64_t, fact *C.uint64_t) C.bool {
	c := cgo.Handle(handle).Value().(*call)
	value, err := c.service(Operation(op), uint64(arg))
	if err != nil {
		c.err = err
		return false
	}
	*fact = C.uint64_t(value)
	return true
}

func word(v bool) C.uint64_t {
	if v {
		return 1
	}
	return 0
}

func text(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }

func Mutate(verb nativeapp.Verb, args []string, hasParent, apply bool, serve Service) (bool, error) {
	var separator, program string
	if verb == nativeapp.Order && len(args) == 2 {
		separator = args[1]
	} else if len(args) >= 4 {
		separator, program = args[2], args[3]
	}
	c := call{service: serve}
	h := cgo.NewHandle(&c)
	defer h.Delete()
	var changed C.uint64_t
	if !C.vive_sm_mutate(C.uint64_t(h), C.uint64_t(verb), C.uint64_t(len(args)), word(hasParent), word(apply), text(separator), C.size_t(len(separator)), text(program), C.size_t(len(program)), &changed) {
		if c.err != nil {
			return false, c.err
		}
		return false, errors.New("native edit refused")
	}
	return changed != 0, nil
}

// Folder observations, in os.ReadDir order. On success each row is replaced
// with its selection bit; a refused candidate is reported by zero-based index.
const (
	Directory byte = 1 << iota
	DotPrefix
	Sibling
	SafeName
)

func SelectFolders(rows []byte) (unsafeIndex int, err error) {
	var problem C.uint64_t
	if !C.vive_sm_folders((*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(rows))), C.size_t(len(rows)), &problem) {
		return -1, errors.New("native folder selection refused")
	}
	return int(problem) - 1, nil
}
