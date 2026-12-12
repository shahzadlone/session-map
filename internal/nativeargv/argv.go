// Package nativeargv binds Go command variables to the Vive argument grammar.
package nativeargv

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#include "api.h"
*/
import "C"

import (
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"strings"
	"unsafe"
)

var errContract = errors.New("native argv parser rejected its adapter input")

func text(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }

type binding struct {
	name string
	text *string
	bit  *bool
}

// FlagSet supports the string and boolean flags used by session-map. Errors
// are returned to the caller, as with ContinueOnError and discarded usage.
type FlagSet struct {
	name     string
	schema   []byte
	bindings []binding
	args     []string
}

func NewFlagSet(name string) *FlagSet { return &FlagSet{name: name} }

func (f *FlagSet) bind(b binding) {
	if strings.HasPrefix(b.name, "-") {
		panic(fmt.Sprintf("flag %q begins with -", b.name))
	}
	if strings.Contains(b.name, "=") {
		panic(fmt.Sprintf("flag %q contains =", b.name))
	}
	for _, old := range f.bindings {
		if old.name == b.name {
			if f.name == "" {
				panic("flag redefined: " + b.name)
			}
			panic(f.name + " flag redefined: " + b.name)
		}
	}
	kind := byte(0)
	if b.bit != nil {
		kind = 1
	}
	f.schema = binary.LittleEndian.AppendUint64(f.schema, uint64(len(b.name)))
	f.schema = append(f.schema, kind)
	f.schema = append(f.schema, b.name...)
	f.bindings = append(f.bindings, b)
}

func (f *FlagSet) String(name, value, usage string) *string {
	p := new(string)
	f.StringVar(p, name, value, usage)
	return p
}

func (f *FlagSet) StringVar(p *string, name, value, _ string) {
	*p = value
	f.bind(binding{name: name, text: p})
}

func (f *FlagSet) Bool(name string, value bool, usage string) *bool {
	p := new(bool)
	f.BoolVar(p, name, value, usage)
	return p
}

func (f *FlagSet) BoolVar(p *bool, name string, value bool, _ string) {
	*p = value
	f.bind(binding{name: name, bit: p})
}

func (f *FlagSet) Args() []string { return f.args }
func (f *FlagSet) NArg() int      { return len(f.args) }
func (f *FlagSet) Arg(i int) string {
	if i < 0 || i >= len(f.args) {
		return ""
	}
	return f.args[i]
}

const (
	stop = iota
	badSyntax
	help
	unknown
	missing
	inlineString
	nextString
	booleanTrue
	booleanFalse
	badBoolean
)

func (f *FlagSet) Parse(args []string) error {
	f.args = args
	var r [5]C.uint64_t // action, consumed, binding, start, end
	for len(f.args) != 0 {
		argv := f.args
		arg := argv[0]
		if !bool(C.vive_sm_argv_option((*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(f.schema))), C.size_t(len(f.schema)),
			text(arg), C.size_t(len(arg)), C.uint64_t(len(argv)), &r[0], &r[1], &r[2], &r[3], &r[4])) {
			return errContract
		}
		f.args = argv[r[1]:]
		switch r[0] {
		case stop:
			return nil
		case badSyntax:
			return fmt.Errorf("bad flag syntax: %s", arg)
		case help:
			return flag.ErrHelp
		case unknown:
			return fmt.Errorf("flag provided but not defined: -%s", arg[r[3]:r[4]])
		case missing:
			return fmt.Errorf("flag needs an argument: -%s", arg[r[3]:r[4]])
		case inlineString:
			*f.bindings[r[2]].text = arg[r[3]:r[4]]
		case nextString:
			*f.bindings[r[2]].text = argv[1]
		case booleanTrue, booleanFalse:
			*f.bindings[r[2]].bit = r[0] == booleanTrue
		case badBoolean:
			b := f.bindings[r[2]]
			*b.bit = false // flag's bool setter assigns the zero value on a parse error.
			return fmt.Errorf("invalid boolean value %q for -%s: parse error", arg[r[3]:r[4]], b.name)
		default:
			return errContract
		}
	}
	return nil
}

// ParseCommand separates the optional map path and verb before any path is
// opened. Both global help flags and the standalone help verb return ErrHelp.
func ParseCommand(args []string) (path, verb string, rest []string, err error) {
	f := NewFlagSet("session-map")
	f.StringVar(&path, "map", "", "portable map path")
	if err = f.Parse(args); err != nil {
		return "", "", nil, err
	}
	first := f.Arg(0)
	var kind C.uint64_t
	if !bool(C.vive_sm_argv_command(text(first), C.size_t(len(first)), C.uint64_t(f.NArg()), &kind)) {
		return "", "", nil, errContract
	}
	switch kind {
	case 0:
		return path, "tui", f.args, nil
	case 1:
		return "", "", nil, flag.ErrHelp
	case 2:
		return path, first, f.args[1:], nil
	default:
		return "", "", nil, errContract
	}
}
