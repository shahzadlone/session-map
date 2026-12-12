// Package nativepersistence provides descriptor and JSON primitives to the
// Vive persistence workflows. A synchronous handle owns all Go values and fds.
package nativepersistence

// #cgo CFLAGS: -D_GNU_SOURCE -I${SRCDIR}/../viveruntime
// #include <fcntl.h>
// #include "api.h"
// #include "host.h"
import "C"

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/cgo"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

const MaxBytes = 4 << 20

type operation struct {
	path, parent, name, temp string
	file, dir                *os.File
	stat                     syscall.Stat_t
	data                     any
	buf                      []byte
	err                      error
}

// Do not clean '..' across symlinks. Drop trailing separators so that a
// no-follow operation always checks the final named directory component.
func directoryName(path string) string {
	name := strings.TrimRight(path, "/")
	if name == "" && path != "" {
		return "/"
	}
	return name
}

func document(path string, data any) *operation {
	dir, name := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	return &operation{path: path, parent: directoryName(dir), name: name, data: data}
}

func bit(v bool) C.uint64_t {
	if v {
		return 1
	}
	return 0
}

func (c *operation) result(ok C.bool, result C.uint64_t) error {
	if c.err != nil {
		return c.err
	}
	if ok {
		switch result {
		case 1:
			return nil
		case 2:
			return errors.New("bindings require a private, user-owned state directory")
		case 3:
			return fmt.Errorf("refusing non-regular, oversized or non-private file %q", c.path)
		case 4:
			return errors.New("invalid or oversized JSON")
		case 5:
			return errors.New("file size limit exceeded")
		}
	}
	return errors.New("native persistence operation failed")
}

func PrivateInfo(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	var value C.uint64_t
	return bool(C.vive_sm_private_mode(C.uint64_t(st.Mode), C.uint64_t(st.Uid), C.uint64_t(os.Geteuid()), &value)) && value != 0
}

func CheckDirectory(path string, create bool) error {
	c := &operation{parent: directoryName(path)}
	h := cgo.NewHandle(c)
	defer h.Delete()
	var result C.uint64_t
	ok := C.vive_sm_check_directory(C.uint64_t(h), bit(create), C.uint64_t(os.Geteuid()), &result)
	return c.result(ok, result)
}

func ReadJSON(path string, dst any, private bool) error {
	c := document(path, dst)
	h := cgo.NewHandle(c)
	defer h.Delete()
	var result C.uint64_t
	ok := C.vive_sm_read_json(C.uint64_t(h), bit(private), C.uint64_t(os.Geteuid()), MaxBytes, &result)
	return c.result(ok, result)
}

func Publish(path string, data any, noReplace, private bool) error {
	c := document(path, data)
	h := cgo.NewHandle(c)
	defer h.Delete()
	var result C.uint64_t
	ok := C.vive_sm_publish_json(C.uint64_t(h), bit(noReplace), bit(private), C.uint64_t(os.Geteuid()), MaxBytes, &result)
	return c.result(ok, result)
}

func RemovePrivate(path string) error {
	c := document(path, nil)
	h := cgo.NewHandle(c)
	defer h.Delete()
	var result C.uint64_t
	ok := C.vive_sm_remove_private(C.uint64_t(h), C.uint64_t(os.Geteuid()), &result)
	return c.result(ok, result)
}

func op(h C.uint64_t) *operation { return cgo.Handle(h).Value().(*operation) }

// Keep the first errno, including during cleanup. Vive controls which calls
// take place; a cleanup failure cannot turn a failed write into a publication.
func (c *operation) record(err error) C.uint64_t {
	if err != nil && c.err == nil {
		c.err = err
	}
	return bit(err == nil)
}

func (c *operation) syscall(op, path string, err error) C.uint64_t {
	if err != nil {
		err = &os.PathError{Op: op, Path: path, Err: err}
	}
	return c.record(err)
}

func (c *operation) object(which C.uint64_t) *os.File {
	if which == 0 {
		return c.file
	}
	return c.dir
}

//export sm_p_mkdir
func sm_p_mkdir(h C.uint64_t) C.uint64_t {
	c := op(h)
	return c.record(os.MkdirAll(c.parent, 0700))
}

//export sm_p_opendir
func sm_p_opendir(h, restricted, writing C.uint64_t) C.uint64_t {
	c := op(h)
	flags := syscall.O_DIRECTORY
	if restricted != 0 {
		flags |= syscall.O_NOFOLLOW
	}
	if writing == 0 {
		flags |= C.O_PATH // fstat/openat only; no read permission is required
	}
	var err error
	c.dir, err = os.OpenFile(c.parent, flags, 0)
	return c.record(err)
}

//export sm_p_open
func sm_p_open(h, relative C.uint64_t) C.uint64_t {
	c := op(h)
	const flags = syscall.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK | syscall.O_CLOEXEC
	if relative == 0 {
		var err error
		c.file, err = os.OpenFile(c.path, flags, 0)
		return c.record(err)
	}
	fd, err := syscall.Openat(int(c.dir.Fd()), c.name, flags, 0)
	if err == nil {
		c.file = os.NewFile(uintptr(fd), c.path)
	}
	return c.syscall("openat", c.path, err)
}

//export sm_p_stat
func sm_p_stat(h, which C.uint64_t) C.uint64_t {
	c := op(h)
	var err error
	if which == 2 {
		err = syscall.Lstat(c.parent, &c.stat)
		c.syscall("lstat", c.parent, err)
	} else {
		f := c.object(which)
		err = syscall.Fstat(int(f.Fd()), &c.stat)
		c.syscall("fstat", f.Name(), err)
	}
	if err != nil {
		return 0
	}
	return C.uint64_t(c.stat.Mode)
}

//export sm_p_uid
func sm_p_uid(h C.uint64_t) C.uint64_t { return C.uint64_t(op(h).stat.Uid) }

//export sm_p_size
func sm_p_size(h C.uint64_t) C.uint64_t { return C.uint64_t(op(h).stat.Size) }

//export sm_p_read
func sm_p_read(h, count C.uint64_t) C.uint64_t {
	c := op(h)
	pos := len(c.buf)
	c.buf = slices.Grow(c.buf, int(count))
	n, err := c.file.Read(c.buf[pos : pos+int(count)])
	c.buf = c.buf[:pos+n]
	if err != nil && err != io.EOF {
		c.record(err)
		return count + 1
	}
	return C.uint64_t(n)
}

//export sm_p_decode
func sm_p_decode(h C.uint64_t) C.uint64_t {
	c := op(h)
	if !utf8.Valid(c.buf) {
		return c.record(errors.New("invalid or oversized JSON"))
	}
	dec := json.NewDecoder(bytes.NewReader(c.buf))
	dec.DisallowUnknownFields()
	if err := dec.Decode(c.data); err != nil {
		return c.record(err)
	}
	// After one complete JSON document, only JSON whitespace is legal. Don't
	// materialize a second (potentially large or deeply nested) value to reject it.
	for _, ch := range c.buf[dec.InputOffset():] {
		switch ch {
		case ' ', '\t', '\r', '\n':
		default:
			return c.record(errors.New("trailing JSON data"))
		}
	}
	return 1
}

//export sm_p_encode
func sm_p_encode(h C.uint64_t) C.uint64_t {
	c := op(h)
	var err error
	c.buf, err = json.MarshalIndent(c.data, "", "  ")
	if c.record(err) == 0 {
		return 0
	}
	return C.uint64_t(len(c.buf)) + 1
}

//export sm_p_create
func sm_p_create(h C.uint64_t) C.uint64_t {
	c := op(h)
	c.temp = ".map-" + rand.Text()
	if c.temp == c.name {
		return 2
	}
	fd, err := syscall.Openat(int(c.dir.Fd()), c.temp, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0600)
	if err == syscall.EEXIST {
		return 2
	}
	if err == nil {
		c.file = os.NewFile(uintptr(fd), c.temp)
	}
	return c.syscall("create", c.temp, err)
}

//export sm_p_write
func sm_p_write(h C.uint64_t) C.uint64_t {
	c := op(h)
	_, err := c.file.Write(append(c.buf, '\n'))
	return c.record(err)
}

//export sm_p_sync
func sm_p_sync(h, which C.uint64_t) C.uint64_t {
	c := op(h)
	return c.record(c.object(which).Sync())
}

//export sm_p_close
func sm_p_close(h, which C.uint64_t) C.uint64_t {
	c := op(h)
	return c.record(c.object(which).Close())
}

//export sm_p_rename
func sm_p_rename(h C.uint64_t) C.uint64_t {
	c := op(h)
	d := int(c.dir.Fd())
	return c.syscall("renameat", c.path, syscall.Renameat(d, c.temp, d, c.name))
}

//export sm_p_link
func sm_p_link(h C.uint64_t) C.uint64_t {
	c := op(h)
	d := c.dir.Fd()
	// syscall exposes renameat and unlinkat but not linkat on Linux.
	from, err := syscall.BytePtrFromString(c.temp)
	if err != nil {
		return c.syscall("linkat", c.temp, err)
	}
	to, err := syscall.BytePtrFromString(c.name)
	if err != nil {
		return c.syscall("linkat", c.path, err)
	}
	_, _, errno := syscall.Syscall6(syscall.SYS_LINKAT, d, uintptr(unsafe.Pointer(from)), d, uintptr(unsafe.Pointer(to)), 0, 0)
	if errno != 0 {
		return c.syscall("linkat", c.path, errno)
	}
	return 1
}

//export sm_p_unlink
func sm_p_unlink(h C.uint64_t) C.uint64_t {
	c := op(h)
	return c.syscall("unlinkat", c.temp, syscall.Unlinkat(int(c.dir.Fd()), c.temp))
}

//export sm_p_remove
func sm_p_remove(h C.uint64_t) C.uint64_t {
	c := op(h)
	return c.syscall("unlinkat", c.path, syscall.Unlinkat(int(c.dir.Fd()), c.name))
}
