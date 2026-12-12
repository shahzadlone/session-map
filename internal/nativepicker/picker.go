// Package nativepicker marshals a validated map and terminal observations to
// the Vive picker. Its buffers contain no Go pointers and are never retained by C.
package nativepicker

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#cgo noescape vive_sm_picker_decode
#cgo noescape vive_sm_picker_topology
#cgo noescape vive_sm_picker_filter
#cgo noescape vive_sm_picker_step
#cgo noescape vive_sm_picker_render
#cgo noescape vive_sm_picker_status
#cgo nocallback vive_sm_picker_decode
#cgo nocallback vive_sm_picker_topology
#cgo nocallback vive_sm_picker_filter
#cgo nocallback vive_sm_picker_step
#cgo nocallback vive_sm_picker_render
#cgo nocallback vive_sm_picker_status
#include "api.h"
*/
import "C"

import (
	"encoding/binary"
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

const (
	Interrupt rune = 0x110000 + iota
	Escape
	Enter
	Backspace
	Up
	Down
	Right
	Left
	PageUp
	PageDown
)

const Timeout = 256

var errContract = errors.New("native picker refused an inconsistent input or state")

type Decoder struct{ state C.uint64_t }

func (d *Decoder) WaitingEscape() bool { return d.state == 1 }

// Push consumes one byte, or Timeout after poll expires. Zero is not an event.
func (d *Decoder) Push(c int) (rune, error) {
	var event C.uint64_t
	if !C.vive_sm_picker_decode(d.state, C.uint64_t(c), &d.state, &event) {
		return 0, errContract
	}
	return rune(event), nil
}

const (
	Browse byte = iota
	Edit
	Preview
	Confirm
	Fresh
	Welcome
	LibraryMenu
	Form
	ReviewEdit
	Overview
	Detail
	Result
)

// Kind is the low two bits; all other facts are independent observations.
const (
	Group = iota
	Local
	Container
	Bay
)
const (
	Bound = 4 << iota
	Pinned
	RegistryKnown
	Registered
	Missing
	RecipeAuthorized
	RecoveryHistory
)

type Effect int

const (
	Nothing Effect = iota
	Quit
	Select
	Refresh
	ShowPreview
	Focus
	Initialize
	Refilter
	NeedPinned
	NeedRegistry
	AlreadyRegistered
	NeedRecipeApproval
	GroupFiltered
	NeedLocalApproval
	NeedContainerApproval
	NotEnrolled
	DiskMissing
	InspectEntry
	ListRecovery
	ImportMap
	AddGroup
	AddLocal
	AddBay
	Rename
	Reparent
	Remove
	NextField
	ApplyReview
	Library
	InputOverflow
	FreshBlocked
	RecordOwner
	Order
	ImportBay
)

const nodeBytes = 36

type Model struct {
	nodes, order, visible, text []byte
	obs, labels, fields, dst    []byte
	state                       [4384]byte
	panel                       []string
	panelWidth                  int
	count                       int
}

func bytePtr(b []byte) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(b))) }
func text(s string) *C.uint8_t    { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }
func size(n int) C.size_t         { return C.size_t(n) }

func New(n int) *Model {
	return &Model{nodes: make([]byte, (n+1)*nodeBytes), order: make([]byte, n*4), visible: make([]byte, n*4), obs: make([]byte, (n+1)*20)}
}

// Node slots are one-based in the ABI; zero represents the synthetic root.
// Go supplies Unicode's lower-case mapping, not the substring/filter policy.
func (m *Model) SetNode(i, parentSlot int, name, bay string) {
	b := m.nodes[(i+1)*nodeBytes:]
	le := binary.LittleEndian
	le.PutUint32(b, uint32(parentSlot))
	le.PutUint32(b[4:], uint32(len(m.text)))
	m.text = append(m.text, name...)
	le.PutUint32(b[8:], uint32(len(m.text)))
	m.text = append(m.text, strings.ToLower(name)...)
	m.text = append(m.text, 0)
	m.text = append(m.text, bay...) // validated lowercase slug
	le.PutUint32(b[12:], uint32(len(m.text)))
}

func (m *Model) Build() error {
	// The output page doubles as temporary merge storage during construction.
	if !C.vive_sm_picker_topology(bytePtr(m.text), size(len(m.text)), bytePtr(m.nodes), size(len(m.nodes)), bytePtr(m.order), size(len(m.order)), bytePtr(m.visible), size(len(m.visible)), C.uint64_t(len(m.order)/4)) {
		return errContract
	}
	return m.Filter()
}

func (m *Model) ExpandAll() error { return m.filter(1) }
func (m *Model) Filter() error    { return m.filter(0) }

func (m *Model) filter(expandAll C.uint64_t) error {
	q := strings.ToLower(m.Query())
	var n C.uint64_t
	if !C.vive_sm_picker_filter(bytePtr(m.text), size(len(m.text)), text(q), size(len(q)), bytePtr(m.order), size(len(m.order)), bytePtr(m.nodes), size(len(m.nodes)), bytePtr(m.visible), size(len(m.visible)), expandAll, &n) {
		return errContract
	}
	m.count = int(n)
	return nil
}

func (m *Model) Count() int     { return m.count }
func (m *Model) Cursor() int    { return int(binary.LittleEndian.Uint32(m.state[:])) }
func (m *Model) Mode() byte     { return m.state[8] }
func (m *Model) SetMode(b byte) { m.state[8] = b }
func (m *Model) Query() string {
	n := binary.LittleEndian.Uint16(m.state[10:])
	return string(m.state[12 : 12+n])
}

// Row returns the original entry index, display depth, and expansion marker.
func (m *Model) Row(index int) (int, int, bool) {
	slot := int(binary.LittleEndian.Uint32(m.visible[index*4:]))
	b := m.nodes[slot*nodeBytes:]
	return slot - 1, int(binary.LittleEndian.Uint32(b[24:])), b[32] != 0
}

func (m *Model) Step(key rune, facts int) (Effect, error) {
	var typed [utf8.UTFMax]byte
	n := 0
	if (m.Mode() == Edit || m.Mode() == Form) && unicode.IsPrint(key) {
		n = utf8.EncodeRune(typed[:], key)
	}
	var effect C.uint64_t
	if !C.vive_sm_picker_step(bytePtr(m.visible), size(len(m.visible)), bytePtr(typed[:n]), size(n), bytePtr(m.nodes), size(len(m.nodes)), bytePtr(m.state[:]), size(len(m.state)), C.uint64_t(m.count), C.uint64_t(key), C.uint64_t(facts), &effect) {
		return Nothing, errContract
	}
	return Effect(effect), nil
}

// Observations are rebuilt only when bindings/registry information is reloaded.
func (m *Model) BeginObservations() { m.labels = m.labels[:0] }

func (m *Model) Observe(i, facts int, id, bay, phase string) {
	rec := m.obs[(i+1)*20:]
	le := binary.LittleEndian
	le.PutUint32(rec, uint32(facts))
	le.PutUint32(rec[4:], uint32(len(m.labels)))
	m.labels = append(m.labels, id...)
	le.PutUint32(rec[8:], uint32(len(m.labels)))
	m.labels = append(m.labels, bay...)
	le.PutUint32(rec[12:], uint32(len(m.labels)))
	m.labels = append(m.labels, phase...)
	le.PutUint32(rec[16:], uint32(len(m.labels)))
}

// SetFields records a mode's observations once, when entering its dialog.
// Offsets, not NULs, delimit the values; control text is never a template.
func (m *Model) SetFields(values ...string) {
	m.fields = append(m.fields[:0], make([]byte, (len(values)+1)*4)...)
	for i, s := range values {
		binary.LittleEndian.PutUint32(m.fields[i*4:], uint32(len(m.fields)))
		m.fields = append(m.fields, s...)
	}
	binary.LittleEndian.PutUint32(m.fields[len(values)*4:], uint32(len(m.fields)))
}

func (m *Model) SetLocalReview(dir string, argv []string) {
	m.SetFields(strconv.QuoteToASCII(dir), "")
	for i, arg := range argv {
		if i != 0 {
			m.fields = append(m.fields, ' ')
		}
		m.fields = strconv.AppendQuoteToASCII(m.fields, arg)
	}
	binary.LittleEndian.PutUint32(m.fields[8:], uint32(len(m.fields)))
}

// A short destination is an exact size request, not a partial frame. Return
// borrowed bytes directly to the terminal writer; no C string or frame copy.
func (m *Model) output(draw func([]byte, *C.uint64_t) C.bool) ([]byte, error) {
	if m.dst == nil {
		m.dst = make([]byte, 4096)
	}
	var n C.uint64_t
	if !draw(m.dst, &n) {
		return nil, errContract
	}
	if n > C.uint64_t(len(m.dst)) {
		m.dst = make([]byte, int(n))
		if !draw(m.dst, &n) || n != C.uint64_t(len(m.dst)) {
			return nil, errContract
		}
	}
	return m.dst[:int(n)], nil
}

func (m *Model) StatusAt(i int) (string, error) {
	slot := C.uint64_t(binary.LittleEndian.Uint32(m.visible[i*4:]))
	s, err := m.output(func(dst []byte, n *C.uint64_t) C.bool {
		return C.vive_sm_picker_status(bytePtr(m.obs), size(len(m.obs)), bytePtr(m.labels), size(len(m.labels)), bytePtr(dst), size(len(dst)), slot, n)
	})
	return string(s), err // list --json retains this status after the next row.
}

func (m *Model) Render(height, width int, color bool, notice Effect) ([]byte, error) {
	if m.Mode() >= LibraryMenu && width != m.panelWidth && width >= 24 {
		m.layoutPanel(width)
	}
	var style C.uint64_t
	if color {
		style = 1
	}
	return m.output(func(dst []byte, n *C.uint64_t) C.bool {
		return C.vive_sm_picker_render(
			bytePtr(m.nodes), size(len(m.nodes)), bytePtr(m.text), size(len(m.text)),
			bytePtr(m.visible), size(len(m.visible)), bytePtr(m.obs), size(len(m.obs)),
			bytePtr(m.labels), size(len(m.labels)), bytePtr(m.fields), size(len(m.fields)),
			bytePtr(m.state[:]), size(len(m.state)), bytePtr(dst), size(len(dst)),
			C.uint64_t(m.count), C.uint64_t(height), C.uint64_t(width), style, C.uint64_t(notice), n,
		)
	})
}
