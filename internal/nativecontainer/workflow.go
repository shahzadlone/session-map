package nativecontainer

// #cgo CFLAGS: -I${SRCDIR}/../viveruntime
// #include "api.h"
// #include "host.h"
import "C"

import (
	"errors"
	"runtime/cgo"
	"unsafe"
)

type Operation uint64

const (
	BindFlags          Operation = C.sm_ctr_op_bind_flags
	Lock               Operation = C.sm_ctr_op_lock_store
	LoadMap            Operation = C.sm_ctr_op_load_map
	SelectEntry        Operation = C.sm_ctr_op_select_entry
	LoadBindings       Operation = C.sm_ctr_op_load_bindings
	CreateClient       Operation = C.sm_ctr_op_create_client
	UseApproval        Operation = C.sm_ctr_op_use_approval
	CheckPinnedDir     Operation = C.sm_ctr_op_check_pinned_dir
	CheckID            Operation = C.sm_ctr_op_check_id
	CheckExecutable    Operation = C.sm_ctr_op_check_executable
	CheckHooks         Operation = C.sm_ctr_op_check_hooks
	Podman             Operation = C.sm_ctr_op_run_podman
	CheckEngine        Operation = C.sm_ctr_op_check_engine
	CheckContainer     Operation = C.sm_ctr_op_check_container
	CheckVolume        Operation = C.sm_ctr_op_check_volume
	PinVolume          Operation = C.sm_ctr_op_pin_volume
	ReadMountInventory Operation = C.sm_ctr_op_read_mountinfo
	CheckStorage       Operation = C.sm_ctr_op_check_storage
	CheckStaticDir     Operation = C.sm_ctr_op_check_static_dir
	ReadOCI            Operation = C.sm_ctr_op_read_oci
	CheckOCI           Operation = C.sm_ctr_op_check_oci
	CheckLayer         Operation = C.sm_ctr_op_check_layer
	PinLayers          Operation = C.sm_ctr_op_pin_layers
	MakeReview         Operation = C.sm_ctr_op_make_review
	SaveApproval       Operation = C.sm_ctr_op_save_approval
	CompareApproval    Operation = C.sm_ctr_op_compare_approval
	PrintReview        Operation = C.sm_ctr_op_print_review
)

const (
	Info = iota + 1
	ContainerInspect
	VolumeInspect
	Start
	Attach
)

type Host interface {
	Effect(Operation, uint64) (uint64, error)
	Word(field uint64, literal string) error
}

type transaction struct {
	host Host
	err  error
}

//export sm_ctr_effect
func sm_ctr_effect(h, op, arg C.uint64_t) C.uint64_t {
	x := cgo.Handle(h).Value().(*transaction)
	result, err := x.host.Effect(Operation(op), uint64(arg))
	if err != nil {
		x.err = err
		return 0
	}
	return C.uint64_t(result)
}

//export sm_ctr_text
func sm_ctr_text(h, field C.uint64_t, p *C.uint8_t, n C.size_t) C.uint64_t {
	x := cgo.Handle(h).Value().(*transaction)
	var literal string
	if n != 0 {
		literal = C.GoStringN((*C.char)(unsafe.Pointer(p)), C.int(n))
	}
	if err := x.host.Word(uint64(field), literal); err != nil {
		x.err = err
		return 0
	}
	return 1
}

func (x *transaction) result(ok C.bool, code C.uint64_t) (int, error) {
	if x.err != nil {
		return -1, x.err
	}
	if !bool(ok) {
		return -1, errors.New("native Podman transaction refused")
	}
	return int(code), nil
}

func Command(host Host, args []string, uid int) (int, error) {
	x := transaction{host: host}
	h := cgo.NewHandle(&x)
	defer h.Delete()
	var verb, first string
	if len(args) > 0 {
		verb = args[0]
	}
	if len(args) > 1 {
		first = args[1]
	}
	var result C.uint64_t
	ok := C.vive_sm_container_command(C.uint64_t(h), text(verb), C.size_t(len(verb)), text(first), C.size_t(len(first)), C.uint64_t(len(args)), C.uint64_t(uid), &result)
	return x.result(ok, result)
}

func Open(host Host, kind string, uid int) (int, error) {
	x := transaction{host: host}
	h := cgo.NewHandle(&x)
	defer h.Delete()
	var result C.uint64_t
	ok := C.vive_sm_container_open(C.uint64_t(h), text(kind), C.size_t(len(kind)), C.uint64_t(uid), &result)
	return x.result(ok, result)
}

func VerifyStorage(host Host) error {
	x := transaction{host: host}
	h := cgo.NewHandle(&x)
	defer h.Delete()
	var result C.uint64_t
	ok := C.vive_sm_container_verify_storage(C.uint64_t(h), &result)
	if code, err := x.result(ok, result); err != nil {
		return err
	} else if code != 1 {
		return errors.New("native Podman storage review refused")
	}
	return nil
}
