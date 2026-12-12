package sessionmap

/*
#include <stdint.h>
#include <stddef.h>
*/
import "C"

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"runtime/cgo"
	"strconv"
	"unsafe"

	"github.com/shahzadlone/session-map/internal/nativeapp"
	"github.com/shahzadlone/session-map/internal/nativeentry"
)

// The same frame serves both POSIX and go install. Process argv (or the Go
// caller's encoded slice) is lent synchronously, never retained after finish.
// Vive owns parsing and effect order; the host owns locations, I/O and errors.
type entryFrame struct {
	wire    []byte
	err     error
	command *invocation
	finish  func() error
}

func (x *invocation) close() {
	if x.lock != nil {
		x.lock.Close()
	}
}

func runEntry(args []string) error {
	size := 8 * len(args)
	for _, arg := range args {
		size += len(arg)
	}
	wire := make([]byte, 0, size)
	for _, arg := range args {
		wire = binary.LittleEndian.AppendUint64(wire, uint64(len(arg)))
		wire = append(wire, arg...)
	}
	h := cgo.NewHandle(&entryFrame{wire: wire})
	return finishEntry(h, nativeentry.Run(uintptr(h), len(args), wire))
}

//export sm_cli_open
func sm_cli_open(data *C.uint8_t, size C.size_t) C.uint64_t {
	return C.uint64_t(cgo.NewHandle(&entryFrame{wire: unsafe.Slice((*byte)(unsafe.Pointer(data)), int(size))}))
}

// text copies the bytes before host operations can retain a string. Offsets
// were computed over this same immutable buffer by checked Core operations.
func (f *entryFrame) text(off, size C.uint64_t) string {
	return string(f.wire[off : off+size])
}

//export sm_cli_notice
func sm_cli_notice(ctx, action, off, size C.uint64_t) C.uint64_t {
	f := cgo.Handle(ctx).Value().(*entryFrame)
	switch action {
	case 1:
		f.err = fmt.Errorf("bad flag syntax: %s", f.text(off, size))
	case 2:
		fmt.Println(usage)
		return 1
	case 3:
		f.err = fmt.Errorf("flag provided but not defined: -%s", f.text(off, size))
	case 4:
		f.err = fmt.Errorf("flag needs an argument: -%s", f.text(off, size))
	default:
		f.err = errors.New("invalid native argument diagnostic")
	}
	return 0
}

//export sm_cli_prepare
func sm_cli_prepare(ctx, mapoff, mapsize, cmdoff, cmdsize, rest, count C.uint64_t) C.uint64_t {
	f := cgo.Handle(ctx).Value().(*entryFrame)
	path := f.text(mapoff, mapsize)
	s, err := locations(path)
	if err != nil {
		f.err = err
		return 0
	}
	cmd := "tui"
	if cmdoff != 0 {
		cmd = f.text(cmdoff, cmdsize)
	}
	// Only the remaining operands need projecting to host strings. The wire
	// is constructed from argv by our two frontends, not read from a map.
	b := f.wire[rest:]
	args := make([]string, int(count))
	for i := range args {
		n := binary.LittleEndian.Uint64(b)
		args[i] = string(b[8 : 8+n])
		b = b[8+n:]
	}
	x := &invocation{store: s, cmd: cmd, args: args, out: os.Stdout, defaultMap: path == ""}
	h, finish := nativeapp.OpenService(x.effect)
	f.command, f.finish = x, finish
	return C.uint64_t(h)
}

func finishEntry(h cgo.Handle, success bool) error {
	f := h.Value().(*entryFrame)
	defer h.Delete()
	if f.command != nil {
		defer f.command.close()
		if err := f.finish(); err != nil {
			return err
		}
	}
	if f.err != nil {
		return f.err
	}
	if !success {
		return errors.New("native command refused")
	}
	return nil
}

// ExitCode prints a single ASCII-quoted diagnostic for both executable frontends.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	s := strconv.QuoteToASCII(err.Error())
	fmt.Fprintln(os.Stderr, "session-map:", s[1:len(s)-1])
	return 1
}

//export sm_cli_exit
func sm_cli_exit(ctx C.uint64_t, success C.int) C.int {
	return C.int(ExitCode(finishEntry(cgo.Handle(ctx), success != 0)))
}
